package namespace

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/example/workflow-api/internal/platform/auth"
	"github.com/example/workflow-api/internal/platform/httpx"
)

type namespaceBody struct {
	Name      string `json:"name" pattern:"^[a-z0-9][a-z0-9-]{1,62}$" example:"team-a"`
	TaskQueue string `json:"taskQueue" minLength:"1" example:"team-a-main"`
}

type createInput struct{ Body namespaceBody }
type createOutput struct{ Body namespaceBody }
type listOutput struct{ Body []namespaceBody }

// Register déclare les routes. Elles sont réservées à l'administrateur.
func Register(api huma.API, repo Repository) {
	huma.Register(api, huma.Operation{
		OperationID: "create-namespace", Method: http.MethodPost, Path: "/namespaces",
		Tags: []string{"namespace"}, DefaultStatus: http.StatusCreated, Security: auth.AdminOnly,
	}, func(ctx context.Context, in *createInput) (*createOutput, error) {
		err := repo.Create(ctx, Namespace{
			ID: uuid.NewString(), Name: in.Body.Name, TaskQueue: in.Body.TaskQueue, CreatedAt: time.Now(),
		})
		if err != nil {
			return nil, httpx.Error(ctx, err)
		}
		return &createOutput{Body: in.Body}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-namespaces", Method: http.MethodGet, Path: "/namespaces",
		Tags: []string{"namespace"}, Security: auth.AdminOnly,
	}, func(ctx context.Context, _ *struct{}) (*listOutput, error) {
		all, err := repo.List(ctx)
		if err != nil {
			return nil, httpx.Error(ctx, err)
		}
		out := &listOutput{Body: make([]namespaceBody, len(all))}
		for i, n := range all {
			out.Body[i] = namespaceBody{Name: n.Name, TaskQueue: n.TaskQueue}
		}
		return out, nil
	})
}
