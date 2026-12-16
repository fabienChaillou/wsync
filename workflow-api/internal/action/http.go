package action

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/example/workflow-api/internal/platform/auth"
	"github.com/example/workflow-api/internal/platform/httpx"
)

type actionBody struct {
	Name         string `json:"name" pattern:"^[a-z0-9][a-z0-9-]{1,62}$" example:"deploy"`
	WorkflowType string `json:"workflowType" minLength:"1" example:"Deploy" doc:"Nom du workflow dans l'application worker"`
	Description  string `json:"description,omitempty"`
}

type createInput struct{ Body actionBody }
type createOutput struct{ Body actionBody }
type listOutput struct{ Body []actionBody }

// Register déclare les routes. Tous les appelants peuvent lire le catalogue,
// seul l'administrateur peut le modifier.
func Register(api huma.API, repo Repository) {
	huma.Register(api, huma.Operation{
		OperationID: "create-action", Method: http.MethodPost, Path: "/actions",
		Tags: []string{"action"}, DefaultStatus: http.StatusCreated, Security: auth.AdminOnly,
	}, func(ctx context.Context, in *createInput) (*createOutput, error) {
		err := repo.Create(ctx, Action{
			ID: uuid.NewString(), Name: in.Body.Name, WorkflowType: in.Body.WorkflowType,
			Description: in.Body.Description, CreatedAt: time.Now(),
		})
		if err != nil {
			return nil, httpx.Error(ctx, err)
		}
		return &createOutput{Body: in.Body}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-actions", Method: http.MethodGet, Path: "/actions", Tags: []string{"action"},
	}, func(ctx context.Context, _ *struct{}) (*listOutput, error) {
		all, err := repo.List(ctx)
		if err != nil {
			return nil, httpx.Error(ctx, err)
		}
		out := &listOutput{Body: make([]actionBody, len(all))}
		for i, a := range all {
			out.Body[i] = actionBody{Name: a.Name, WorkflowType: a.WorkflowType, Description: a.Description}
		}
		return out, nil
	})
}
