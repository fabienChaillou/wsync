package runs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/example/terraform-api/internal/model"
)

// fakeRun implémente client.WorkflowRun (l'interface embarquée couvre
// les méthodes non utilisées).
type fakeRun struct {
	client.WorkflowRun
	id, runID string
	result    any
	err       error
}

func (r *fakeRun) GetID() string    { return r.id }
func (r *fakeRun) GetRunID() string { return r.runID }
func (r *fakeRun) Get(_ context.Context, valuePtr interface{}) error {
	if r.err != nil {
		return r.err
	}
	if valuePtr == nil || r.result == nil {
		return nil
	}
	// Simule le data converter JSON de Temporal.
	b, err := json.Marshal(r.result)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, valuePtr)
}

type fakeClient struct {
	// ExecuteWorkflow
	gotOpts     client.StartWorkflowOptions
	gotWorkflow interface{}
	gotArgs     []interface{}
	execErr     error
	// DescribeWorkflowExecution
	desc    *workflowservice.DescribeWorkflowExecutionResponse
	descErr error
	// GetWorkflow
	run         *fakeRun
	gotGetRunID string
}

func (f *fakeClient) ExecuteWorkflow(_ context.Context, opts client.StartWorkflowOptions, wf interface{}, args ...interface{}) (client.WorkflowRun, error) {
	f.gotOpts, f.gotWorkflow, f.gotArgs = opts, wf, args
	if f.execErr != nil {
		return nil, f.execErr
	}
	return &fakeRun{id: opts.ID, runID: "run-123"}, nil
}

func (f *fakeClient) DescribeWorkflowExecution(_ context.Context, _, _ string) (*workflowservice.DescribeWorkflowExecutionResponse, error) {
	return f.desc, f.descErr
}

func (f *fakeClient) GetWorkflow(_ context.Context, _ string, runID string) client.WorkflowRun {
	f.gotGetRunID = runID
	return f.run
}

func describe(status enumspb.WorkflowExecutionStatus, start, end *time.Time) *workflowservice.DescribeWorkflowExecutionResponse {
	info := &workflowpb.WorkflowExecutionInfo{
		Execution: &commonpb.WorkflowExecution{WorkflowId: "terraform-abc", RunId: "run-123"},
		Status:    status,
	}
	if start != nil {
		info.StartTime = timestamppb.New(*start)
	}
	if end != nil {
		info.CloseTime = timestamppb.New(*end)
	}
	return &workflowservice.DescribeWorkflowExecutionResponse{WorkflowExecutionInfo: info}
}

func newTestService(c *fakeClient) *Service {
	s := NewService(c, Config{TaskQueue: "tq", WorkflowName: "TerraformWorkflow", ExecutionTimeout: time.Minute})
	s.newID = func() string { return "abc" }
	return s
}

func TestNewService_Defaults(t *testing.T) {
	s := NewService(&fakeClient{}, Config{})
	assert.Equal(t, "terraform-task-queue", s.cfg.TaskQueue)
	assert.Equal(t, "TerraformWorkflow", s.cfg.WorkflowName)
	assert.Equal(t, 30*time.Minute, s.cfg.ExecutionTimeout)
	assert.Equal(t, "terraform-", s.cfg.IDPrefix)
	assert.NotEmpty(t, s.newID())
}

func TestStart(t *testing.T) {
	c := &fakeClient{}
	req := model.RunRequest{Variables: map[string]string{"pet_prefix": "dev"}}

	res, err := newTestService(c).Start(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, model.StartResult{WorkflowID: "terraform-abc", RunID: "run-123"}, res)
	assert.Equal(t, "terraform-abc", c.gotOpts.ID)
	assert.Equal(t, "tq", c.gotOpts.TaskQueue)
	assert.Equal(t, time.Minute, c.gotOpts.WorkflowExecutionTimeout)
	assert.Equal(t, "TerraformWorkflow", c.gotWorkflow, "workflow started by name")
	require.Len(t, c.gotArgs, 1)
	assert.Equal(t, req, c.gotArgs[0])
}

func TestStart_Error(t *testing.T) {
	c := &fakeClient{execErr: errors.New("connection refused")}
	_, err := newTestService(c).Start(context.Background(), model.RunRequest{})
	require.ErrorContains(t, err, "connection refused")
}

func TestStatus_Running(t *testing.T) {
	start := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	c := &fakeClient{desc: describe(enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING, &start, nil)}

	st, err := newTestService(c).Status(context.Background(), "terraform-abc")

	require.NoError(t, err)
	assert.Equal(t, model.StatusRunning, st.Status)
	assert.Equal(t, "run-123", st.RunID)
	require.NotNil(t, st.StartTime)
	assert.True(t, start.Equal(*st.StartTime))
	assert.Nil(t, st.CloseTime)
	assert.Nil(t, st.Result)
	assert.Empty(t, c.gotGetRunID, "GetWorkflow must not be called while running")
}

func TestStatus_Completed(t *testing.T) {
	start, end := time.Now().Add(-time.Minute), time.Now()
	c := &fakeClient{
		desc: describe(enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED, &start, &end),
		run: &fakeRun{result: map[string]any{
			"workspace_dir": "/w/terraform-abc",
			"applied":       true,
			"steps":         []map[string]any{{"step": "init", "stdout": "ok"}, {"step": "plan"}, {"step": "apply"}},
			"outputs":       map[string]any{"pet_name": "dev-cat"},
		}},
	}

	st, err := newTestService(c).Status(context.Background(), "terraform-abc")

	require.NoError(t, err)
	assert.Equal(t, model.StatusCompleted, st.Status)
	assert.Equal(t, "run-123", c.gotGetRunID)
	require.NotNil(t, st.Result)
	assert.True(t, st.Result.Applied)
	assert.Len(t, st.Result.Steps, 3)
	assert.Equal(t, "dev-cat", st.Result.Outputs["pet_name"])
	assert.NotNil(t, st.CloseTime)
}

func TestStatus_CompletedResultError(t *testing.T) {
	c := &fakeClient{
		desc: describe(enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED, nil, nil),
		run:  &fakeRun{err: errors.New("decode failed")},
	}
	_, err := newTestService(c).Status(context.Background(), "terraform-abc")
	require.ErrorContains(t, err, "decode failed")
}

const planFailure = "terraform plan failed: terraform plan -input=false -no-color -out=tfplan -var=property1=foo: exit status 1\n" +
	"Error: Value for undeclared variable\n\n" +
	"A variable named \"property1\" was assigned on the command line, but the root\n" +
	"module does not declare a variable of that name."

func TestStatus_Failed(t *testing.T) {
	cause := temporal.NewApplicationError(planFailure, "TerraformError")
	c := &fakeClient{
		desc: describe(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED, nil, nil),
		run:  &fakeRun{err: fmt.Errorf("workflow execution error (type: TerraformWorkflow): %w", cause)},
	}

	st, err := newTestService(c).Status(context.Background(), "terraform-abc")

	require.NoError(t, err)
	assert.Equal(t, model.StatusFailed, st.Status)
	assert.Nil(t, st.Result)
	require.NotNil(t, st.Error)
	assert.Equal(t, &model.RunError{
		Message:   "terraform plan failed: terraform plan -input=false -no-color -out=tfplan -var=property1=foo: exit status 1",
		Type:      "TerraformError",
		Retryable: true,
		Details: []string{
			"Error: Value for undeclared variable",
			`A variable named "property1" was assigned on the command line, but the root`,
			"module does not declare a variable of that name.",
		},
	}, st.Error)
}

func TestParseFailure_NonRetryable(t *testing.T) {
	cause := temporal.NewNonRetryableApplicationError("invalid variable name \"a b\"", "InvalidInput", nil)
	got := ParseFailure(fmt.Errorf("wrapped: %w", cause))
	assert.Equal(t, "InvalidInput", got.Type)
	assert.False(t, got.Retryable)
	assert.Equal(t, `invalid variable name "a b"`, got.Message)
	assert.Empty(t, got.Details)
}

func TestParseFailure_NonApplicationError(t *testing.T) {
	// Timeout, annulation… : on garde la cause la plus profonde.
	err := fmt.Errorf("workflow execution error: %w", fmt.Errorf("activity error: %w", errors.New("activity StartToClose timeout")))
	got := ParseFailure(err)
	assert.Equal(t, "activity StartToClose timeout", got.Message)
	assert.Empty(t, got.Type)
	assert.Empty(t, got.Activity)
}

func TestStatus_NotFound(t *testing.T) {
	c := &fakeClient{descErr: serviceerror.NewNotFound("workflow not found for ID: x")}
	_, err := newTestService(c).Status(context.Background(), "x")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestStatus_DescribeError(t *testing.T) {
	c := &fakeClient{descErr: serviceerror.NewUnavailable("down")}
	_, err := newTestService(c).Status(context.Background(), "x")
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrNotFound)
}

func TestMapStatus(t *testing.T) {
	cases := map[enumspb.WorkflowExecutionStatus]model.Status{
		enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:          model.StatusRunning,
		enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:        model.StatusCompleted,
		enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:           model.StatusFailed,
		enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:         model.StatusCanceled,
		enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:       model.StatusTerminated,
		enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:        model.StatusTimedOut,
		enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW: model.StatusContinuedAsNew,
		enumspb.WORKFLOW_EXECUTION_STATUS_UNSPECIFIED:      model.StatusUnknown,
	}
	for in, want := range cases {
		assert.Equal(t, want, MapStatus(in), in.String())
	}
}

func TestRootCause(t *testing.T) {
	assert.Equal(t, "plain", rootCause(errors.New("plain")).Error())
	assert.Equal(t, "inner", rootCause(fmt.Errorf("a: %w", fmt.Errorf("b: %w", errors.New("inner")))).Error())
}
