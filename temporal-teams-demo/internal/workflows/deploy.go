package workflows

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"example.com/temporal-teams-demo/internal/activities"
	"example.com/temporal-teams-demo/internal/shared"
)

// DeployWorkflow : plan -> attente d'approbation (signal, timeout 10 min) -> apply -> notify.
// Le même code sert toutes les équipes ; l'équipe est une donnée, pas un namespace.
func DeployWorkflow(ctx workflow.Context, in shared.DeployInput) (string, error) {
	status := shared.DeployStatus{Step: "planning"}

	if err := workflow.SetQueryHandler(ctx, shared.QueryStatus, func() (shared.DeployStatus, error) {
		return status, nil
	}); err != nil {
		return "", err
	}

	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: time.Minute,
		HeartbeatTimeout:    10 * time.Second,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second,
			MaximumAttempts: 3,
		},
	})

	var a *activities.Activities

	var plan string
	if err := workflow.ExecuteActivity(ctx, a.Plan, in).Get(ctx, &plan); err != nil {
		return "", err
	}

	// Attente de l'approbation, ou expiration.
	status.Step = "waiting-approval"
	approveCh := workflow.GetSignalChannel(ctx, shared.SignalApprove)
	timerCtx, cancelTimer := workflow.WithCancel(ctx)
	timer := workflow.NewTimer(timerCtx, 10*time.Minute)

	expired := false
	sel := workflow.NewSelector(ctx)
	sel.AddReceive(approveCh, func(ch workflow.ReceiveChannel, _ bool) {
		ch.Receive(ctx, &status.Approved)
		cancelTimer()
	})
	sel.AddFuture(timer, func(f workflow.Future) {
		if f.Get(ctx, nil) == nil {
			expired = true
		}
	})
	sel.Select(ctx)

	switch {
	case expired:
		status.Step = "expired"
	case !status.Approved:
		status.Step = "rejected"
	default:
		status.Step = "applying"
		if err := workflow.ExecuteActivity(ctx, a.Apply, in).Get(ctx, nil); err != nil {
			status.Step = "failed"
			return "", err
		}
		status.Step = "done"
	}

	_ = workflow.ExecuteActivity(ctx, a.Notify, in.Team, status.Step).Get(ctx, nil)
	return status.Step, nil
}
