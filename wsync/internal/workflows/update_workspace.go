package workflows

import (
	"errors"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"example.com/wsync/internal/contracts"
)

// UpdateWorkspaceWorkflow enchaîne les workflows existants, l'un après l'autre,
// et expose leur avancement via la query contracts.ProgressQuery.
//
// Un échec d'étape n'est PAS renvoyé comme erreur du workflow : il est porté
// dans le résultat ([]StepStatus). Ainsi le résultat est conservé par Temporal
// et le serveur peut le relire même sans worker disponible.
func UpdateWorkspaceWorkflow(ctx workflow.Context, p contracts.SyncPlan) ([]contracts.StepStatus, error) {
	type step struct {
		name  string
		input any
	}
	var steps []step
	if p.SwitchBranch != nil {
		steps = append(steps, step{contracts.SwitchBranchWorkflow, *p.SwitchBranch})
	}
	if p.CopyTf != nil {
		steps = append(steps, step{contracts.CopyTfstateAndTfvarsWorkflow, *p.CopyTf})
	}
	if p.GitPull != nil {
		steps = append(steps, step{contracts.GitPullWorkflow, *p.GitPull})
	}

	progress := make([]contracts.StepStatus, len(steps))
	for i, s := range steps {
		progress[i] = contracts.StepStatus{Workflow: s.name, Status: contracts.StepPending}
	}
	if err := workflow.SetQueryHandler(ctx, contracts.ProgressQuery, func() ([]contracts.StepStatus, error) {
		return progress, nil
	}); err != nil {
		return nil, err
	}

	parentID := workflow.GetInfo(ctx).WorkflowExecution.ID
	for i, s := range steps {
		progress[i].Status = contracts.StepRunning

		cctx := workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
			WorkflowID: parentID + "-" + s.name,
		})
		if err := workflow.ExecuteChildWorkflow(cctx, s.name, s.input).Get(ctx, nil); err != nil {
			progress[i].Status = contracts.StepFailed
			progress[i].Error = userMessage(err)
			for j := i + 1; j < len(steps); j++ {
				progress[j].Status = contracts.StepSkipped
			}
			workflow.GetLogger(ctx).Error("step failed", "workflow", s.name, "error", err)
			return progress, nil
		}
		progress[i].Status = contracts.StepSucceeded
	}
	return progress, nil
}

// userMessage extrait le message métier (ApplicationError) au lieu de toute la
// chaîne "child workflow execution error (...): activity error (...): ...".
func userMessage(err error) string {
	var appErr *temporal.ApplicationError
	if errors.As(err, &appErr) {
		return appErr.Error()
	}
	return err.Error()
}
