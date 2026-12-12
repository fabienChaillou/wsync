// Package activities contient les activités Temporal qui pilotent Terraform.
package activities

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/example/terraform-worker/internal/terraform"
)

// Types d'erreurs applicatives (utilisés dans la RetryPolicy et côté API).
const (
	ErrTypeInvalidInput = "InvalidInput"
	ErrTypeTerraform    = "TerraformError"
)

// MaxOutputBytes limite la taille des sorties renvoyées dans l'historique
// Temporal (la limite d'un payload est de 2 Mo).
const MaxOutputBytes = 32 * 1024

// TerraformRunner est l'abstraction utilisée par les activités
// (implémentée par *terraform.Runner, remplacée par un fake en test).
type TerraformRunner interface {
	Init(ctx context.Context, dir string) (terraform.Result, error)
	Plan(ctx context.Context, dir string, vars map[string]string) (terraform.Result, error)
	Apply(ctx context.Context, dir string) (terraform.Result, error)
	Output(ctx context.Context, dir string) (map[string]any, terraform.Result, error)
}

var _ TerraformRunner = (*terraform.Runner)(nil)

// StepResult est le compte rendu d'une étape terraform.
type StepResult struct {
	Step       string `json:"step"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// PlanInput est l'entrée de l'activité Plan.
type PlanInput struct {
	Dir       string            `json:"dir"`
	Variables map[string]string `json:"variables,omitempty"`
}

// Activities regroupe les activités ; enregistrer un pointeur sur le worker.
type Activities struct {
	Runner      TerraformRunner
	TemplateDir string // projet terraform modèle
	WorkDir     string // racine des répertoires d'exécution
}

// PrepareWorkspace copie le projet modèle dans un répertoire propre au run.
func (a *Activities) PrepareWorkspace(ctx context.Context, runID string) (string, error) {
	if err := terraform.ValidateRunID(runID); err != nil {
		return "", temporal.NewNonRetryableApplicationError(err.Error(), ErrTypeInvalidInput, err)
	}
	dir, err := terraform.PrepareWorkspace(a.TemplateDir, a.WorkDir, runID)
	if err != nil {
		return "", fmt.Errorf("prepare workspace: %w", err)
	}
	activity.GetLogger(ctx).Info("workspace ready", "dir", dir)
	return dir, nil
}

// Init exécute `terraform init` (réessayable : téléchargement des providers).
func (a *Activities) Init(ctx context.Context, dir string) (StepResult, error) {
	return a.step(ctx, "init", dir, true, func() (terraform.Result, error) {
		return a.Runner.Init(ctx, dir)
	})
}

// Plan exécute `terraform plan -out=tfplan`.
func (a *Activities) Plan(ctx context.Context, in PlanInput) (StepResult, error) {
	if err := terraform.ValidateVariables(in.Variables); err != nil {
		return StepResult{}, temporal.NewNonRetryableApplicationError(err.Error(), ErrTypeInvalidInput, err)
	}
	return a.step(ctx, "plan", in.Dir, true, func() (terraform.Result, error) {
		return a.Runner.Plan(ctx, in.Dir, in.Variables)
	})
}

// Apply applique le plan. Non réessayable : un plan déjà (partiellement)
// appliqué devient "stale", un nouveau run est nécessaire.
func (a *Activities) Apply(ctx context.Context, dir string) (StepResult, error) {
	return a.step(ctx, "apply", dir, false, func() (terraform.Result, error) {
		return a.Runner.Apply(ctx, dir)
	})
}

// Output lit les outputs terraform.
func (a *Activities) Output(ctx context.Context, dir string) (map[string]any, error) {
	if err := terraform.EnsureInside(a.WorkDir, dir); err != nil {
		return nil, temporal.NewNonRetryableApplicationError(err.Error(), ErrTypeInvalidInput, err)
	}
	outs, res, err := a.Runner.Output(ctx, dir)
	if err != nil {
		return nil, temporal.NewApplicationError(failureMessage("output", err, res.Stderr), ErrTypeTerraform)
	}
	return outs, nil
}

func (a *Activities) step(ctx context.Context, name, dir string, retryable bool, fn func() (terraform.Result, error)) (StepResult, error) {
	if err := terraform.EnsureInside(a.WorkDir, dir); err != nil {
		return StepResult{}, temporal.NewNonRetryableApplicationError(err.Error(), ErrTypeInvalidInput, err)
	}
	logger := activity.GetLogger(ctx)
	logger.Info("terraform step started", "step", name, "dir", dir)

	start := time.Now()
	res, err := fn()
	sr := StepResult{
		Step:       name,
		Stdout:     Truncate(res.Stdout, MaxOutputBytes),
		Stderr:     Truncate(res.Stderr, MaxOutputBytes),
		DurationMs: time.Since(start).Milliseconds(),
	}
	if err != nil {
		logger.Error("terraform step failed", "step", name, "error", err)
		msg := failureMessage(name, err, res.Stderr)
		if retryable {
			return sr, temporal.NewApplicationError(msg, ErrTypeTerraform, sr)
		}
		return sr, temporal.NewNonRetryableApplicationError(msg, ErrTypeTerraform, err, sr)
	}
	logger.Info("terraform step completed", "step", name, "duration_ms", sr.DurationMs)
	return sr, nil
}

func failureMessage(step string, err error, stderr string) string {
	msg := fmt.Sprintf("terraform %s failed: %v", step, err)
	if s := strings.TrimSpace(Truncate(stderr, 2048)); s != "" {
		msg += "\n" + s
	}
	return msg
}

// Truncate conserve la fin du texte (les erreurs terraform sont à la fin).
func Truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	const marker = "...(truncated)\n"
	if max <= len(marker) {
		return s[len(s)-max:]
	}
	return marker + s[len(s)-(max-len(marker)):]
}
