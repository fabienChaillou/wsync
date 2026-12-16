// Package workflows contient les implémentations des workflows déclarés
// dans shared/workflows. Code déterministe uniquement (pas d'I/O ici).
package workflows

import (
	"fmt"
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/fabienChaillou/platform/shared/contracts"
	wf "github.com/fabienChaillou/platform/shared/workflows"
	"github.com/fabienChaillou/platform/worker/internal/activities"
)

// Implementations relie chaque nom du catalogue partagé à sa fonction.
func Implementations() map[wf.Name]any {
	return map[wf.Name]any{
		wf.RunAction:        RunAction,
		wf.CleanupWorkspace: CleanupWorkspace,
	}
}

// a sert uniquement à référencer les méthodes d'activities de façon typée.
var a *activities.Activities

// Appels à l'API : courts, retentés.
func apiCtx(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 30 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second, BackoffCoefficient: 2, MaximumAttempts: 10,
		},
	})
}

// Exécution : longue, jamais retentée automatiquement.
func execCtx(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 2 * time.Hour,
		HeartbeatTimeout:    0, // à activer quand l'executor enverra des heartbeats
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 1},
	})
}

// RunAction : running → execute → succeeded|failed, en tenant le workspace à jour.
func RunAction(ctx workflow.Context, in wf.RunActionInput) (wf.RunActionResult, error) {
	log := workflow.GetLogger(ctx)
	api := apiCtx(ctx)

	if err := workflow.ExecuteActivity(api, a.UpdateAction, in.ActionID,
		contracts.ActionPatch{Status: contracts.Ptr(contracts.ActionRunning)}).Get(ctx, nil); err != nil {
		return wf.RunActionResult{}, fmt.Errorf("mark action running: %w", err)
	}
	if err := workflow.ExecuteActivity(api, a.UpdateWorkspace, in.WorkspaceID,
		contracts.WorkspacePatch{Status: contracts.Ptr(contracts.WorkspaceBusy)}).Get(ctx, nil); err != nil {
		return wf.RunActionResult{}, fmt.Errorf("mark workspace busy: %w", err)
	}

	var res activities.ExecuteResult
	execErr := workflow.ExecuteActivity(execCtx(ctx), a.Execute,
		activities.ExecuteInput{WorkspaceID: in.WorkspaceID, Type: in.Type}).Get(ctx, &res)

	actionPatch := contracts.ActionPatch{Status: contracts.Ptr(contracts.ActionSucceeded), Output: &res.Output}
	wsPatch := contracts.WorkspacePatch{Status: contracts.Ptr(contracts.WorkspaceIdle)}
	if execErr != nil {
		log.Error("action failed", "action_id", in.ActionID, "error", execErr)
		actionPatch = contracts.ActionPatch{Status: contracts.Ptr(contracts.ActionFailed), Error: contracts.Ptr(execErr.Error())}
		wsPatch.Status = contracts.Ptr(contracts.WorkspaceErrored)
	}

	// Ces mises à jour doivent passer même si le workflow est annulé.
	final, cancel := workflow.NewDisconnectedContext(api)
	defer cancel()
	if err := workflow.ExecuteActivity(final, a.UpdateAction, in.ActionID, actionPatch).Get(final, nil); err != nil {
		return wf.RunActionResult{}, fmt.Errorf("finalize action: %w", err)
	}
	if err := workflow.ExecuteActivity(final, a.UpdateWorkspace, in.WorkspaceID, wsPatch).Get(final, nil); err != nil {
		return wf.RunActionResult{}, fmt.Errorf("finalize workspace: %w", err)
	}

	if execErr != nil {
		return wf.RunActionResult{}, execErr
	}
	return wf.RunActionResult{Output: res.Output}, nil
}

// CleanupWorkspace : exemple de workflow sur la task queue "maintenance".
func CleanupWorkspace(ctx workflow.Context, in wf.CleanupWorkspaceInput) error {
	return workflow.ExecuteActivity(apiCtx(ctx), a.UpdateWorkspace, in.WorkspaceID,
		contracts.WorkspacePatch{Status: contracts.Ptr(contracts.WorkspaceArchived)}).Get(ctx, nil)
}
