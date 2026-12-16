package workflow

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/example/workflow-api/internal/platform/httpx"
)

type launchInput struct {
	Namespace string `path:"namespace"`
	Body      struct {
		Action string         `json:"action" minLength:"1" example:"deploy"`
		Params map[string]any `json:"params,omitempty" doc:"Paramètres transmis tels quels au workflow. N'y mettez aucun secret."`
	}
}

type getInput struct {
	Namespace string `path:"namespace"`
	ID        string `path:"id" format:"uuid"`
}

type workflowOutput struct {
	Body struct {
		ID        string    `json:"id"`
		Action    string    `json:"action"`
		Status    Status    `json:"status" enum:"pending,started"`
		CreatedAt time.Time `json:"createdAt"`
	}
}

func newWorkflowOutput(w Workflow) *workflowOutput {
	out := &workflowOutput{}
	out.Body.ID, out.Body.Action = w.ID, w.Action.Name
	out.Body.Status, out.Body.CreatedAt = w.Status, w.CreatedAt
	return out
}

func Register(api huma.API, svc *Service) {
	huma.Register(api, huma.Operation{
		OperationID: "launch-workflow", Method: http.MethodPost, Path: "/namespaces/{namespace}/workflows",
		Tags: []string{"workflow"}, DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, in *launchInput) (*workflowOutput, error) {
		var params json.RawMessage
		if in.Body.Params != nil {
			b, err := json.Marshal(in.Body.Params)
			if err != nil {
				return nil, httpx.Error(ctx, err)
			}
			params = b
		}
		w, err := svc.Launch(ctx, in.Namespace, in.Body.Action, params)
		if err != nil {
			return nil, httpx.Error(ctx, err)
		}
		return newWorkflowOutput(w), nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-workflow", Method: http.MethodGet, Path: "/namespaces/{namespace}/workflows/{id}",
		Tags: []string{"workflow"},
	}, func(ctx context.Context, in *getInput) (*workflowOutput, error) {
		w, err := svc.Get(ctx, in.Namespace, in.ID)
		if err != nil {
			return nil, httpx.Error(ctx, err)
		}
		return newWorkflowOutput(w), nil
	})
}
