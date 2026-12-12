// Package httpapi expose les endpoints Huma.
package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/example/terraform-api/internal/model"
	"github.com/example/terraform-api/internal/runs"
)

// RunService est implémenté par *runs.Service (fake dans les tests).
type RunService interface {
	Start(ctx context.Context, req model.RunRequest) (model.StartResult, error)
	Status(ctx context.Context, workflowID string) (model.RunStatus, error)
}

var _ RunService = (*runs.Service)(nil)

// CreateRunInput : POST /runs
type CreateRunInput struct {
	Body model.RunRequest
}

// CreateRunBody est le corps de la réponse 202.
type CreateRunBody struct {
	WorkflowID string `json:"workflow_id" doc:"Identifiant du workflow Temporal"`
	RunID      string `json:"run_id" doc:"Identifiant de l'exécution"`
	StatusURL  string `json:"status_url" doc:"URL à interroger pour connaître le résultat"`
}

// CreateRunOutput : réponse 202 + en-tête Location.
type CreateRunOutput struct {
	Location string `header:"Location"`
	Body     CreateRunBody
}

// GetRunInput : GET /runs/{workflowId}
type GetRunInput struct {
	WorkflowID string `path:"workflowId" minLength:"1" maxLength:"128" pattern:"^[A-Za-z0-9][A-Za-z0-9_-]*$" doc:"Identifiant renvoyé par POST /runs"`
}

// GetRunOutput : statut du workflow.
type GetRunOutput struct {
	Body model.RunStatus
}

type handlers struct {
	svc    RunService
	logger *slog.Logger
}

// Register enregistre les opérations sur l'API Huma.
func Register(api huma.API, svc RunService, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	h := &handlers{svc: svc, logger: logger}

	huma.Register(api, huma.Operation{
		OperationID:   "create-run",
		Method:        http.MethodPost,
		Path:          "/runs",
		Summary:       "Lancer terraform init/plan/apply",
		Description:   "Démarre un workflow Temporal exécuté par le worker terraform. Renvoie immédiatement l'identifiant du workflow.",
		Tags:          []string{"runs"},
		DefaultStatus: http.StatusAccepted,
	}, h.createRun)

	huma.Register(api, huma.Operation{
		OperationID: "get-run",
		Method:      http.MethodGet,
		Path:        "/runs/{workflowId}",
		Summary:     "Statut et résultat d'une exécution",
		Tags:        []string{"runs"},
	}, h.getRun)
}

func (h *handlers) createRun(ctx context.Context, in *CreateRunInput) (*CreateRunOutput, error) {
	if err := in.Body.Validate(); err != nil {
		return nil, huma.Error422UnprocessableEntity(err.Error())
	}
	res, err := h.svc.Start(ctx, in.Body)
	if err != nil {
		h.logger.ErrorContext(ctx, "start workflow failed", "error", err)
		return nil, huma.Error502BadGateway("unable to start workflow")
	}
	statusURL := "/runs/" + res.WorkflowID
	return &CreateRunOutput{
		Location: statusURL,
		Body:     CreateRunBody{WorkflowID: res.WorkflowID, RunID: res.RunID, StatusURL: statusURL},
	}, nil
}

func (h *handlers) getRun(ctx context.Context, in *GetRunInput) (*GetRunOutput, error) {
	st, err := h.svc.Status(ctx, in.WorkflowID)
	if err != nil {
		if errors.Is(err, runs.ErrNotFound) {
			return nil, huma.Error404NotFound("workflow " + in.WorkflowID + " not found")
		}
		h.logger.ErrorContext(ctx, "get workflow status failed", "workflow_id", in.WorkflowID, "error", err)
		return nil, huma.Error502BadGateway("unable to query workflow")
	}
	return &GetRunOutput{Body: st}, nil
}
