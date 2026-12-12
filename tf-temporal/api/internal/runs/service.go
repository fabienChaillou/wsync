// Package runs démarre et interroge les workflows Temporal.
package runs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/api/workflowservice/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/temporal"

	"github.com/example/terraform-api/internal/model"
)

// ErrNotFound est renvoyée quand le workflow n'existe pas.
var ErrNotFound = errors.New("workflow not found")

// TemporalClient est le sous-ensemble de client.Client utilisé ici
// (facilite les tests avec un fake).
type TemporalClient interface {
	ExecuteWorkflow(ctx context.Context, options client.StartWorkflowOptions, workflow interface{}, args ...interface{}) (client.WorkflowRun, error)
	DescribeWorkflowExecution(ctx context.Context, workflowID, runID string) (*workflowservice.DescribeWorkflowExecutionResponse, error)
	GetWorkflow(ctx context.Context, workflowID string, runID string) client.WorkflowRun
}

var _ TemporalClient = client.Client(nil)

// Config paramètre le service.
type Config struct {
	TaskQueue        string        // doit correspondre à celle du worker
	WorkflowName     string        // nom d'enregistrement côté worker
	ExecutionTimeout time.Duration // durée max d'une exécution
	IDPrefix         string
}

// Service implémente httpapi.RunService.
type Service struct {
	client TemporalClient
	cfg    Config
	newID  func() string
}

// NewService crée le service avec des valeurs par défaut raisonnables.
func NewService(c TemporalClient, cfg Config) *Service {
	if cfg.TaskQueue == "" {
		cfg.TaskQueue = "terraform-task-queue"
	}
	if cfg.WorkflowName == "" {
		cfg.WorkflowName = "TerraformWorkflow"
	}
	if cfg.ExecutionTimeout == 0 {
		cfg.ExecutionTimeout = 30 * time.Minute
	}
	if cfg.IDPrefix == "" {
		cfg.IDPrefix = "terraform-"
	}
	return &Service{client: c, cfg: cfg, newID: func() string { return uuid.NewString() }}
}

// Start démarre un workflow terraform.
func (s *Service) Start(ctx context.Context, req model.RunRequest) (model.StartResult, error) {
	opts := client.StartWorkflowOptions{
		ID:                       s.cfg.IDPrefix + s.newID(),
		TaskQueue:                s.cfg.TaskQueue,
		WorkflowExecutionTimeout: s.cfg.ExecutionTimeout,
	}
	run, err := s.client.ExecuteWorkflow(ctx, opts, s.cfg.WorkflowName, req)
	if err != nil {
		return model.StartResult{}, fmt.Errorf("start workflow: %w", err)
	}
	return model.StartResult{WorkflowID: run.GetID(), RunID: run.GetRunID()}, nil
}

// Status interroge Temporal ; si le workflow est terminé, récupère son
// résultat ou son erreur.
func (s *Service) Status(ctx context.Context, workflowID string) (model.RunStatus, error) {
	desc, err := s.client.DescribeWorkflowExecution(ctx, workflowID, "")
	if err != nil {
		var nf *serviceerror.NotFound
		if errors.As(err, &nf) {
			return model.RunStatus{}, ErrNotFound
		}
		return model.RunStatus{}, fmt.Errorf("describe workflow: %w", err)
	}

	info := desc.GetWorkflowExecutionInfo()
	out := model.RunStatus{
		WorkflowID: workflowID,
		RunID:      info.GetExecution().GetRunId(),
		Status:     MapStatus(info.GetStatus()),
	}
	if ts := info.GetStartTime(); ts != nil {
		t := ts.AsTime()
		out.StartTime = &t
	}
	if ts := info.GetCloseTime(); ts != nil {
		t := ts.AsTime()
		out.CloseTime = &t
	}

	switch out.Status {
	case model.StatusCompleted:
		var res model.WorkflowResult
		if err := s.client.GetWorkflow(ctx, workflowID, out.RunID).Get(ctx, &res); err != nil {
			return model.RunStatus{}, fmt.Errorf("get workflow result: %w", err)
		}
		out.Result = &res
	case model.StatusFailed, model.StatusCanceled, model.StatusTerminated, model.StatusTimedOut:
		if err := s.client.GetWorkflow(ctx, workflowID, out.RunID).Get(ctx, nil); err != nil {
			out.Error = ParseFailure(err)
		}
	}
	return out, nil
}

// MapStatus convertit le statut Temporal en statut de l'API.
func MapStatus(s enumspb.WorkflowExecutionStatus) model.Status {
	switch s {
	case enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING:
		return model.StatusRunning
	case enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		return model.StatusCompleted
	case enumspb.WORKFLOW_EXECUTION_STATUS_FAILED:
		return model.StatusFailed
	case enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED:
		return model.StatusCanceled
	case enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED:
		return model.StatusTerminated
	case enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT:
		return model.StatusTimedOut
	case enumspb.WORKFLOW_EXECUTION_STATUS_CONTINUED_AS_NEW:
		return model.StatusContinuedAsNew
	default:
		return model.StatusUnknown
	}
}

// ParseFailure transforme l'erreur d'un workflow en erreur structurée.
//
// La chaîne d'erreurs Temporal est typiquement :
// WorkflowExecutionError → ActivityError → ApplicationError.
// On lit chaque niveau avec errors.As plutôt que de parser Error(), qui
// ajoute des préfixes ("activity error (type: Plan, …)") et suffixes
// ("(type: TerraformError, retryable: true)") peu lisibles.
func ParseFailure(err error) *model.RunError {
	out := &model.RunError{}

	var actErr *temporal.ActivityError
	if errors.As(err, &actErr) {
		out.Activity = actErr.ActivityType().GetName()
	}

	var msg string
	var appErr *temporal.ApplicationError
	if errors.As(err, &appErr) {
		msg = appErr.Message()
		out.Type = appErr.Type()
		out.Retryable = !appErr.NonRetryable()
	} else {
		msg = rootCause(err).Error() // timeout, annulation, terminaison…
	}

	out.Message, out.Details = model.SplitMessage(msg)
	return out
}

// rootCause renvoie l'erreur la plus profonde de la chaîne.
func rootCause(err error) error {
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}
