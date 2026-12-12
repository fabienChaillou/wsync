package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"example.com/wsync/internal/contracts"
	"example.com/wsync/internal/wsync"
)

type OperationGetter interface {
	GetOperation(ctx context.Context, workspaceID, operationID string) (wsync.Operation, error)
}

type GetOperationInput struct {
	ID          string `path:"id"`
	OperationID string `path:"operationId"`
}

type OperationBody struct {
	OperationID string                 `json:"operationId"`
	Status      string                 `json:"status" enum:"running,succeeded,failed"`
	Error       string                 `json:"error,omitempty"`
	Steps       []contracts.StepStatus `json:"steps"`
}

type GetOperationOutput struct {
	Body OperationBody
}

// RegisterGetOperation : état global de l'opération + succès/erreur de chaque workflow.
func RegisterGetOperation(api huma.API, g OperationGetter) {
	huma.Register(api, huma.Operation{
		OperationID: "get-workspace-operation",
		Method:      http.MethodGet,
		Path:        "/workspaces/{id}/operations/{operationId}",
		Summary:     "Avancement des workflows d'une mise à jour de workspace",
	}, func(ctx context.Context, in *GetOperationInput) (*GetOperationOutput, error) {
		op, err := g.GetOperation(ctx, in.ID, in.OperationID)
		if errors.Is(err, wsync.ErrOperationNotFound) {
			return nil, huma.Error404NotFound("operation not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("cannot read operation", err)
		}
		return &GetOperationOutput{Body: OperationBody{
			OperationID: op.ID,
			Status:      op.Status,
			Error:       op.Error,
			Steps:       op.Steps,
		}}, nil
	})
}
