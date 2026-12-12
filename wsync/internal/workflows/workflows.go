// Package workflows : code du worker. Ne dépend que de contracts et du SDK Temporal.
package workflows

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"example.com/wsync/internal/contracts"
)

// a sert uniquement à référencer les méthodes d'activité (pattern Temporal classique).
var a *Activities

func withActivityOptions(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: 5 * time.Minute,
		RetryPolicy:         &temporal.RetryPolicy{MaximumAttempts: 3},
	})
}

func GitPullWorkflow(ctx workflow.Context, in contracts.GitPullInput) error {
	return workflow.ExecuteActivity(withActivityOptions(ctx), a.GitPull, in).Get(ctx, nil)
}

func SwitchBranchWorkflow(ctx workflow.Context, in contracts.SwitchBranchInput) error {
	if err := workflow.ExecuteActivity(withActivityOptions(ctx), a.GitCheckout, in).Get(ctx, nil); err != nil {
		return err
	}
	if !in.PullAfter {
		return nil
	}
	return runGitPullChild(ctx, contracts.GitPullInput{
		WorkspaceID: in.WorkspaceID,
		RepoURL:     in.RepoURL,
		Branch:      in.ToBranch,
		Directory:   in.Directory,
	})
}

func CopyTfstateAndTfvarsWorkflow(ctx workflow.Context, in contracts.CopyTfstateAndTfvarsInput) error {
	if err := workflow.ExecuteActivity(withActivityOptions(ctx), a.CopyTfFiles, in).Get(ctx, nil); err != nil {
		return err
	}
	if !in.PullAfter {
		return nil
	}
	return runGitPullChild(ctx, contracts.GitPullInput{
		WorkspaceID: in.WorkspaceID,
		RepoURL:     in.RepoURL,
		Branch:      in.Branch,
		Directory:   in.ToDirectory,
	})
}

func runGitPullChild(ctx workflow.Context, in contracts.GitPullInput) error {
	ctx = workflow.WithChildOptions(ctx, workflow.ChildWorkflowOptions{
		WorkflowID: workflow.GetInfo(ctx).WorkflowExecution.ID + "-pull",
	})
	return workflow.ExecuteChildWorkflow(ctx, contracts.GitPullWorkflow, in).Get(ctx, nil)
}

// registry : sous-ensemble commun à worker.Worker et au TestWorkflowEnvironment.
type registry interface {
	RegisterWorkflowWithOptions(w interface{}, options workflow.RegisterOptions)
	RegisterActivity(a interface{})
}

// Register enregistre les workflows sous les noms définis dans contracts.
func Register(r registry, acts *Activities) {
	r.RegisterWorkflowWithOptions(GitPullWorkflow, workflow.RegisterOptions{Name: contracts.GitPullWorkflow})
	r.RegisterWorkflowWithOptions(SwitchBranchWorkflow, workflow.RegisterOptions{Name: contracts.SwitchBranchWorkflow})
	r.RegisterWorkflowWithOptions(CopyTfstateAndTfvarsWorkflow, workflow.RegisterOptions{Name: contracts.CopyTfstateAndTfvarsWorkflow})
	r.RegisterWorkflowWithOptions(UpdateWorkspaceWorkflow, workflow.RegisterOptions{Name: contracts.UpdateWorkspaceWorkflow})
	r.RegisterActivity(acts)
}
