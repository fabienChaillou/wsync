package variable

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/example/workflow-api/internal/platform/httpx"
)

type setInput struct {
	Namespace string `path:"namespace"`
	Key       string `path:"key" pattern:"^[A-Za-z_][A-Za-z0-9_]{0,127}$" example:"AWS_REGION"`
	Body      struct {
		Value  string `json:"value"`
		Secret bool   `json:"secret,omitempty" doc:"Stocke la valeur dans Vault"`
	}
}

type listInput struct {
	Namespace string `path:"namespace"`
}

type variableItem struct {
	Key    string `json:"key"`
	Value  string `json:"value,omitempty" doc:"Absente pour une variable secrète"`
	Secret bool   `json:"secret"`
}

type listOutput struct{ Body []variableItem }

func Register(api huma.API, svc *Service) {
	huma.Register(api, huma.Operation{
		OperationID: "set-variable", Method: http.MethodPut, Path: "/namespaces/{namespace}/variables/{key}",
		Tags: []string{"variable"}, DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *setInput) (*struct{}, error) {
		if err := svc.Set(ctx, in.Namespace, in.Key, in.Body.Value, in.Body.Secret); err != nil {
			return nil, httpx.Error(ctx, err)
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-variables", Method: http.MethodGet, Path: "/namespaces/{namespace}/variables",
		Tags: []string{"variable"},
	}, func(ctx context.Context, in *listInput) (*listOutput, error) {
		all, err := svc.List(ctx, in.Namespace)
		if err != nil {
			return nil, httpx.Error(ctx, err)
		}
		out := &listOutput{Body: make([]variableItem, len(all))}
		for i, v := range all {
			out.Body[i] = variableItem{Key: v.Key, Secret: v.Secret}
			if !v.Secret {
				out.Body[i].Value = v.Value
			}
		}
		return out, nil
	})
}
