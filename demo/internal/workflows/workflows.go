package workflows

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/workflow"
)

// OrchestratorWorkflow garantit la séquence A -> B -> C.
func OrchestratorWorkflow(ctx workflow.Context, in OrchestratorInput) (OrchestratorResult, error) {
	parentID := workflow.GetInfo(ctx).WorkflowExecution.ID
	var out OrchestratorResult

	if err := runChild(ctx, ChildID(parentID, "a"), WorkflowA, in.A, &out.A); err != nil {
		return out, err
	}
	if err := runChild(ctx, ChildID(parentID, "b"), WorkflowB, in.B, &out.B); err != nil {
		return out, err
	}
	if err := runChild(ctx, ChildID(parentID, "c"), WorkflowC, in.C, &out.C); err != nil {
		return out, err
	}
	return out, nil
}

func runChild(ctx workflow.Context, id string, wf interface{}, in interface{}, out interface{}) error {
	cctx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
		WorkflowID: id, // task queue héritée du parent
	})
	return workflow.ExecuteChildWorkflow(cctx, wf, in).Get(cctx, out)
}

func WorkflowA(ctx workflow.Context, in InputA) (string, error) {
	if err := workflow.Sleep(ctx, 2*time.Second); err != nil {
		return "", err
	}
	return fmt.Sprintf("A ok (name=%s)", in.Name), nil
}

func WorkflowB(ctx workflow.Context, in InputB) (string, error) {
	if err := workflow.Sleep(ctx, 2*time.Second); err != nil {
		return "", err
	}
	return fmt.Sprintf("B ok (count=%d)", in.Count), nil
}

func WorkflowC(ctx workflow.Context, in InputC) (string, error) {
	if err := workflow.Sleep(ctx, 2*time.Second); err != nil {
		return "", err
	}
	return fmt.Sprintf("C ok (enabled=%t, tags=%v)", in.Enabled, in.Tags), nil
}
