package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/fabienChaillou/platform/api/internal/model"
	"github.com/fabienChaillou/platform/api/pkg/temporal"
	"github.com/fabienChaillou/platform/shared/contracts"
)

// ActionRunner est le port vers service.ActionService.
type ActionRunner interface {
	Run(ctx context.Context, workspaceID uuid.UUID, t contracts.ActionType) (*model.Action, error)
}

// ---- GET /workflows/{workflow_id} : statut, résultat et erreur ----

type WorkflowStatusInput struct {
	WorkflowID string `path:"workflow_id" doc:"ID du workflow Temporal"`
	Namespace  string `query:"namespace" required:"true" doc:"Namespace Temporal"`
	RunID      string `query:"run_id" doc:"Run ID (dernier run si vide)"`
}

type WorkflowStatusOutput struct{ Body *temporal.WorkflowState }

func RegisterWorkflowStatus(api huma.API, reader temporal.Reader) {
	huma.Register(api, huma.Operation{
		OperationID: "get-workflow-status",
		Method:      http.MethodGet,
		Path:        "/workflows/{workflow_id}",
		Summary:     "Statut, résultat et erreur d'un workflow Temporal",
		Tags:        []string{"Workflows"},
	}, func(ctx context.Context, in *WorkflowStatusInput) (*WorkflowStatusOutput, error) {
		st, err := reader.Describe(ctx, in.Namespace, in.WorkflowID, in.RunID)
		if err != nil {
			return nil, toHTTPError(ctx, err, "workflow execution not found")
		}
		return &WorkflowStatusOutput{Body: st}, nil
	})
}

// ---- POST /workspaces/{id}/actions : DB + démarrage de workflow ----

type RunActionInput struct {
	ID   string `path:"id" format:"uuid" doc:"UUID du workspace"`
	Body struct {
		Type contracts.ActionType `json:"type" enum:"plan,apply,destroy"`
	}
}

func RegisterRunAction(api huma.API, runner ActionRunner) {
	huma.Register(api, huma.Operation{
		OperationID:   "run-workspace-action",
		Method:        http.MethodPost,
		Path:          "/workspaces/{id}/actions",
		Summary:       "Crée une action et démarre le workflow Temporal",
		Tags:          []string{"Actions"},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, in *RunActionInput) (*ItemOutput[model.Action], error) {
		id, err := parseID(in.ID)
		if err != nil {
			return nil, err
		}
		a, err := runner.Run(ctx, id, in.Body.Type)
		if err != nil {
			return nil, toHTTPError(ctx, err, "workspace not found")
		}
		return &ItemOutput[model.Action]{Body: a}, nil
	})
}
