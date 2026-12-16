package temporal

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	commonpb "go.temporal.io/api/common/v1"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	workflowpb "go.temporal.io/api/workflow/v1"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/mocks"
)

type staticProvider map[string]client.Client

func (p staticProvider) Get(ns string) (client.Client, error) {
	c, ok := p[ns]
	if !ok {
		return nil, ErrUnknownNamespace
	}
	return c, nil
}

func describeResp(status enumspb.WorkflowExecutionStatus) *workflowservice.DescribeWorkflowExecutionResponse {
	return &workflowservice.DescribeWorkflowExecutionResponse{
		WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{
			Execution: &commonpb.WorkflowExecution{WorkflowId: "wf-1", RunId: "run-1"},
			Type:      &commonpb.WorkflowType{Name: "RunActionWorkflow"},
			TaskQueue: "actions",
			Status:    status,
		},
	}
}

func TestDescribeRunningDoesNotFetchResult(t *testing.T) {
	c := &mocks.Client{}
	c.On("DescribeWorkflowExecution", mock.Anything, "wf-1", "").
		Return(describeResp(enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING), nil)

	st, err := NewGateway(staticProvider{"ns": c}).Describe(context.Background(), "ns", "wf-1", "")
	require.NoError(t, err)
	require.Equal(t, "run-1", st.RunID)
	require.Nil(t, st.Result)
	c.AssertNotCalled(t, "GetWorkflow", mock.Anything, mock.Anything, mock.Anything)
}

func TestDescribeCompletedReturnsResult(t *testing.T) {
	run := &mocks.WorkflowRun{}
	run.On("Get", mock.Anything, mock.Anything).
		Run(func(args mock.Arguments) {
			*(args.Get(1).(*any)) = map[string]any{"output": "ok"}
		}).Return(nil)

	c := &mocks.Client{}
	c.On("DescribeWorkflowExecution", mock.Anything, "wf-1", "").
		Return(describeResp(enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED), nil)
	c.On("GetWorkflow", mock.Anything, "wf-1", "run-1").Return(run)

	st, err := NewGateway(staticProvider{"ns": c}).Describe(context.Background(), "ns", "wf-1", "")
	require.NoError(t, err)
	require.Equal(t, map[string]any{"output": "ok"}, st.Result)
	require.Empty(t, st.Error)
}

func TestDescribeFailedReturnsError(t *testing.T) {
	run := &mocks.WorkflowRun{}
	run.On("Get", mock.Anything, mock.Anything).Return(errors.New("boom"))

	c := &mocks.Client{}
	c.On("DescribeWorkflowExecution", mock.Anything, "wf-1", "").
		Return(describeResp(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), nil)
	c.On("GetWorkflow", mock.Anything, "wf-1", "run-1").Return(run)

	st, err := NewGateway(staticProvider{"ns": c}).Describe(context.Background(), "ns", "wf-1", "")
	require.NoError(t, err)
	require.Equal(t, "boom", st.Error)
}

func TestDescribeNotFound(t *testing.T) {
	c := &mocks.Client{}
	c.On("DescribeWorkflowExecution", mock.Anything, "nope", "").
		Return(nil, serviceerror.NewNotFound("missing"))

	_, err := NewGateway(staticProvider{"ns": c}).Describe(context.Background(), "ns", "nope", "")
	require.ErrorIs(t, err, ErrNotFound)
}

func TestUnknownNamespace(t *testing.T) {
	_, err := NewGateway(staticProvider{}).Describe(context.Background(), "x", "wf", "")
	require.ErrorIs(t, err, ErrUnknownNamespace)
}
