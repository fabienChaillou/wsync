package temporal

import (
	"context"
	"errors"
	"fmt"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/fabienChaillou/platform/shared/workflows"
)

// StartRequest décrit un démarrage de workflow.
type StartRequest struct {
	ID       string
	Workflow workflows.Definition
	Args     []any
}

// Execution identifie une exécution démarrée.
type Execution struct {
	Namespace  string `json:"namespace"`
	WorkflowID string `json:"workflow_id"`
	RunID      string `json:"run_id"`
}

// WorkflowState est la vue "lecture" d'une exécution.
type WorkflowState struct {
	Namespace  string     `json:"namespace"`
	WorkflowID string     `json:"workflow_id"`
	RunID      string     `json:"run_id"`
	Type       string     `json:"type"`
	TaskQueue  string     `json:"task_queue"`
	Status     string     `json:"status" doc:"Running, Completed, Failed, Canceled, Terminated, ContinuedAsNew, TimedOut"`
	StartTime  *time.Time `json:"start_time,omitempty"`
	CloseTime  *time.Time `json:"close_time,omitempty"`
	Result     any        `json:"result,omitempty"`
	Error      string     `json:"error,omitempty"`
}

// Starter démarre des workflows (port utilisé par les services).
type Starter interface {
	Start(ctx context.Context, namespace string, req StartRequest) (Execution, error)
}

// Reader lit l'état d'un workflow (port utilisé par les handlers).
type Reader interface {
	Describe(ctx context.Context, namespace, workflowID, runID string) (*WorkflowState, error)
}

// Gateway implémente Starter et Reader au-dessus d'un ClientProvider.
type Gateway struct {
	clients ClientProvider
}

var (
	_ Starter = (*Gateway)(nil)
	_ Reader  = (*Gateway)(nil)
)

func NewGateway(clients ClientProvider) *Gateway { return &Gateway{clients: clients} }

func (g *Gateway) Start(ctx context.Context, namespace string, req StartRequest) (Execution, error) {
	c, err := g.clients.Get(namespace)
	if err != nil {
		return Execution{}, err
	}
	run, err := c.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        req.ID,
		TaskQueue: string(req.Workflow.TaskQueue),
	}, string(req.Workflow.Name), req.Args...)
	if err != nil {
		return Execution{}, fmt.Errorf("temporal: start %s: %w", req.Workflow.Name, err)
	}
	return Execution{Namespace: namespace, WorkflowID: run.GetID(), RunID: run.GetRunID()}, nil
}

func (g *Gateway) Describe(ctx context.Context, namespace, workflowID, runID string) (*WorkflowState, error) {
	c, err := g.clients.Get(namespace)
	if err != nil {
		return nil, err
	}
	desc, err := c.DescribeWorkflowExecution(ctx, workflowID, runID)
	if err != nil {
		var nf *serviceerror.NotFound
		if errors.As(err, &nf) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("temporal: describe: %w", err)
	}

	info := desc.GetWorkflowExecutionInfo()
	state := &WorkflowState{
		Namespace:  namespace,
		WorkflowID: info.GetExecution().GetWorkflowId(),
		RunID:      info.GetExecution().GetRunId(),
		Type:       info.GetType().GetName(),
		TaskQueue:  info.GetTaskQueue(),
		Status:     info.GetStatus().String(),
		StartTime:  toTime(info.GetStartTime()),
		CloseTime:  toTime(info.GetCloseTime()),
	}

	if !isClosedWithOutcome(info.GetStatus()) {
		return state, nil // Running / ContinuedAsNew : pas de résultat, on ne bloque pas.
	}

	var result any
	if err := c.GetWorkflow(ctx, state.WorkflowID, state.RunID).Get(ctx, &result); err != nil {
		state.Error = err.Error()
	} else {
		state.Result = result
	}
	return state, nil
}

func isClosedWithOutcome(s enumspb.WorkflowExecutionStatus) bool {
	switch s {
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED,
		enumspb.WORKFLOW_EXECUTION_STATUS_FAILED,
		enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED,
		enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED,
		enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		return true
	default:
		return false
	}
}

func toTime(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	t := ts.AsTime()
	return &t
}
