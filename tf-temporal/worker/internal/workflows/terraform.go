// Package workflows contient le workflow Temporal init → plan → apply.
package workflows

import (
	"time"

	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/example/terraform-worker/internal/activities"
	"github.com/example/terraform-worker/internal/terraform"
)

// Name est le nom sous lequel le workflow est enregistré.
// L'API démarre le workflow par ce nom (pas d'import Go partagé).
const Name = "TerraformWorkflow"

// Input est le corps envoyé par l'API (même forme JSON côté API).
type Input struct {
	Variables map[string]string `json:"variables,omitempty"`
	PlanOnly  bool              `json:"plan_only,omitempty"`
}

// Result est le résultat du workflow, relu par l'API.
type Result struct {
	WorkspaceDir string                  `json:"workspace_dir"`
	Applied      bool                    `json:"applied"`
	Steps        []activities.StepResult `json:"steps"`
	Outputs      map[string]any          `json:"outputs,omitempty"`
}

// ActivityOptions retourne les options communes des activités.
func ActivityOptions() workflow.ActivityOptions {
	return workflow.ActivityOptions{
		StartToCloseTimeout: 10 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval:        2 * time.Second,
			BackoffCoefficient:     2,
			MaximumInterval:        30 * time.Second,
			MaximumAttempts:        3,
			NonRetryableErrorTypes: []string{activities.ErrTypeInvalidInput},
		},
	}
}

// TerraformWorkflow prépare un répertoire dédié puis lance init, plan et
// (sauf plan_only) apply, et enfin lit les outputs.
func TerraformWorkflow(ctx workflow.Context, in Input) (Result, error) {
	logger := workflow.GetLogger(ctx)

	if err := terraform.ValidateVariables(in.Variables); err != nil {
		return Result{}, temporal.NewNonRetryableApplicationError(err.Error(), activities.ErrTypeInvalidInput, err)
	}

	ctx = workflow.WithActivityOptions(ctx, ActivityOptions())
	var a *activities.Activities
	var res Result

	// L'ID du workflow sert de nom de répertoire : un run = un état terraform.
	runID := workflow.GetInfo(ctx).WorkflowExecution.ID
	if err := workflow.ExecuteActivity(ctx, a.PrepareWorkspace, runID).Get(ctx, &res.WorkspaceDir); err != nil {
		return Result{}, err
	}

	step := func(fn any, arg any) error {
		var sr activities.StepResult
		if err := workflow.ExecuteActivity(ctx, fn, arg).Get(ctx, &sr); err != nil {
			return err
		}
		res.Steps = append(res.Steps, sr)
		return nil
	}

	if err := step(a.Init, res.WorkspaceDir); err != nil {
		return Result{}, err
	}
	if err := step(a.Plan, activities.PlanInput{Dir: res.WorkspaceDir, Variables: in.Variables}); err != nil {
		return Result{}, err
	}
	if in.PlanOnly {
		logger.Info("plan only, skipping apply")
		return res, nil
	}
	if err := step(a.Apply, res.WorkspaceDir); err != nil {
		return Result{}, err
	}
	res.Applied = true

	if err := workflow.ExecuteActivity(ctx, a.Output, res.WorkspaceDir).Get(ctx, &res.Outputs); err != nil {
		return Result{}, err
	}
	logger.Info("terraform workflow completed", "dir", res.WorkspaceDir)
	return res, nil
}
