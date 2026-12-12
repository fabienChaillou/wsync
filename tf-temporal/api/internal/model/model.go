// Package model définit les DTO de l'API. Il ne dépend que de la
// bibliothèque standard : la forme JSON est identique à celle attendue
// par le worker (les deux applications ne partagent pas de code Go).
package model

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// RunRequest est le corps de POST /runs (= Input du workflow).
type RunRequest struct {
	Variables map[string]string `json:"variables,omitempty" doc:"Variables Terraform passées en -var (ex: pet_prefix, pet_length)"`
	PlanOnly  bool              `json:"plan_only,omitempty" doc:"Si vrai, s'arrête après le plan (pas d'apply)"`
}

// MaxVariables est le nombre maximum de variables acceptées.
const MaxVariables = 50

var varNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// Validate vérifie la requête avant de solliciter Temporal.
func (r RunRequest) Validate() error {
	if len(r.Variables) > MaxVariables {
		return fmt.Errorf("too many variables: %d (max %d)", len(r.Variables), MaxVariables)
	}
	for k, v := range r.Variables {
		if !varNameRe.MatchString(k) {
			return fmt.Errorf("invalid variable name %q", k)
		}
		if len(v) > 1024 {
			return fmt.Errorf("variable %q value too long", k)
		}
	}
	return nil
}

// StartResult est renvoyé au démarrage d'un workflow.
type StartResult struct {
	WorkflowID string `json:"workflow_id"`
	RunID      string `json:"run_id"`
}

// Status est l'état simplifié d'une exécution.
type Status string

const (
	StatusRunning        Status = "running"
	StatusCompleted      Status = "completed"
	StatusFailed         Status = "failed"
	StatusCanceled       Status = "canceled"
	StatusTerminated     Status = "terminated"
	StatusTimedOut       Status = "timed_out"
	StatusContinuedAsNew Status = "continued_as_new"
	StatusUnknown        Status = "unknown"
)

// IsTerminal indique si l'exécution est terminée.
func (s Status) IsTerminal() bool {
	switch s {
	case StatusRunning, StatusUnknown:
		return false
	}
	return true
}

// StepResult reflète activities.StepResult côté worker.
type StepResult struct {
	Step       string `json:"step"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr,omitempty"`
	DurationMs int64  `json:"duration_ms"`
}

// WorkflowResult reflète workflows.Result côté worker.
type WorkflowResult struct {
	WorkspaceDir string         `json:"workspace_dir"`
	Applied      bool           `json:"applied"`
	Steps        []StepResult   `json:"steps"`
	Outputs      map[string]any `json:"outputs,omitempty"`
}

// RunStatus est la réponse de GET /runs/{workflowId}.
type RunStatus struct {
	WorkflowID string          `json:"workflow_id"`
	RunID      string          `json:"run_id"`
	Status     Status          `json:"status" enum:"running,completed,failed,canceled,terminated,timed_out,continued_as_new,unknown"`
	StartTime  *time.Time      `json:"start_time,omitempty"`
	CloseTime  *time.Time      `json:"close_time,omitempty"`
	Result     *WorkflowResult `json:"result,omitempty" doc:"Présent quand status=completed"`
	Error      *RunError       `json:"error,omitempty" doc:"Présent quand le workflow a échoué"`
}

// RunError est l'erreur d'un workflow, découpée pour être lisible.
type RunError struct {
	Message   string   `json:"message" doc:"Première ligne de l'erreur"`
	Type      string   `json:"type,omitempty" doc:"Type d'erreur applicative (ex: TerraformError, InvalidInput)"`
	Activity  string   `json:"activity,omitempty" doc:"Activité en échec (Init, Plan, Apply…)"`
	Retryable bool     `json:"retryable" doc:"L'erreur était-elle réessayable côté worker"`
	Details   []string `json:"details,omitempty" doc:"Suite du message (sortie terraform), une entrée par ligne"`
}

// SplitMessage sépare la première ligne (message) du reste (détails).
// Les lignes vides sont supprimées et les fins de ligne nettoyées.
func SplitMessage(msg string) (string, []string) {
	msg = strings.ReplaceAll(msg, "\r\n", "\n")
	var lines []string
	for _, l := range strings.Split(msg, "\n") {
		if l = strings.TrimRight(l, " \t"); strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return "", nil
	}
	return strings.TrimSpace(lines[0]), lines[1:]
}
