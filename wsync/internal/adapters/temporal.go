package adapters

import (
	"context"
	"errors"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"

	"example.com/wsync/internal/contracts"
	"example.com/wsync/internal/wsync"
)

// TemporalWorkflows implémente wsync.WorkflowStarter et wsync.OperationReader.
// Les workflows sont désignés par leur NOM : le serveur n'importe pas le code du worker.
type TemporalWorkflows struct {
	Client    client.Client
	TaskQueue string
}

// Start démarre le workflow sans attendre sa fin.
func (t *TemporalWorkflows) Start(ctx context.Context, id, workflow string, input any) error {
	_, err := t.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        id,
		TaskQueue: t.TaskQueue,
	}, workflow, input)
	return err
}

// Read lit l'état de l'exécution et l'avancement des étapes :
//   - en cours  → query "progress" (lue en direct sur le worker)
//   - terminé   → résultat du workflow (stocké par Temporal, pas besoin de worker)
//   - autre     → query en best effort (terminated, timed out…)
func (t *TemporalWorkflows) Read(ctx context.Context, id string) (wsync.RawOperation, error) {
	desc, err := t.Client.DescribeWorkflowExecution(ctx, id, "")
	var nf *serviceerror.NotFound
	if errors.As(err, &nf) {
		return wsync.RawOperation{}, wsync.ErrOperationNotFound
	}
	if err != nil {
		return wsync.RawOperation{}, err
	}

	raw := wsync.RawOperation{Execution: mapStatus(desc.GetWorkflowExecutionInfo().GetStatus())}

	switch raw.Execution {
	case wsync.ExecCompleted:
		err = t.Client.GetWorkflow(ctx, id, "").Get(ctx, &raw.Steps)
	case wsync.ExecRunning:
		err = t.queryProgress(ctx, id, &raw.Steps)
	default:
		_ = t.queryProgress(ctx, id, &raw.Steps)
	}
	return raw, err
}

func (t *TemporalWorkflows) queryProgress(ctx context.Context, id string, out *[]contracts.StepStatus) error {
	v, err := t.Client.QueryWorkflow(ctx, id, "", contracts.ProgressQuery)
	if err != nil {
		return err
	}
	return v.Get(out)
}

func mapStatus(s enumspb.WorkflowExecutionStatus) string {
	switch s {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:
		return wsync.ExecRunning
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		return wsync.ExecCompleted
	case enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:
		return wsync.ExecFailed
	case enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:
		return wsync.ExecCanceled
	case enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:
		return wsync.ExecTerminated
	case enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		return wsync.ExecTimedOut
	default:
		return "unknown"
	}
}
