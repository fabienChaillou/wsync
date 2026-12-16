// Package activities : effets de bord du worker. Ne dépend que de ports
// (API, Executor) → testable sans réseau.
package activities

import (
	"context"
	"errors"

	"go.temporal.io/sdk/temporal"

	"github.com/fabienChaillou/platform/shared/contracts"
	"github.com/fabienChaillou/platform/worker/internal/apiclient"
	"github.com/fabienChaillou/platform/worker/internal/executor"
)

// API est le sous-ensemble de l'API REST dont le worker a besoin.
type API interface {
	UpdateAction(ctx context.Context, id string, p contracts.ActionPatch) error
	UpdateWorkspace(ctx context.Context, id string, p contracts.WorkspacePatch) error
	ListVariables(ctx context.Context, workspaceID string) (map[string]string, error)
}

// Activities est enregistré tel quel sur le worker (une activity par méthode).
type Activities struct {
	API  API
	Exec executor.Executor
}

func (a *Activities) UpdateAction(ctx context.Context, id string, p contracts.ActionPatch) error {
	return classify(a.API.UpdateAction(ctx, id, p))
}

func (a *Activities) UpdateWorkspace(ctx context.Context, id string, p contracts.WorkspacePatch) error {
	return classify(a.API.UpdateWorkspace(ctx, id, p))
}

// ExecuteInput est l'entrée de l'activity Execute.
type ExecuteInput struct {
	WorkspaceID string               `json:"workspace_id"`
	Type        contracts.ActionType `json:"type"`
}

// ExecuteResult est la sortie de l'activity Execute.
type ExecuteResult struct {
	Output string `json:"output"`
}

// Execute récupère les variables (hors historique Temporal) puis exécute.
// Un échec d'exécution n'est PAS retenté (un apply ne doit pas rejouer seul).
func (a *Activities) Execute(ctx context.Context, in ExecuteInput) (ExecuteResult, error) {
	vars, err := a.API.ListVariables(ctx, in.WorkspaceID)
	if err != nil {
		return ExecuteResult{}, classify(err)
	}
	out, err := a.Exec.Run(ctx, executor.Request{WorkspaceID: in.WorkspaceID, Type: in.Type, Variables: vars})
	if err != nil {
		return ExecuteResult{}, temporal.NewNonRetryableApplicationError(err.Error(), "ExecutionFailed", err)
	}
	return ExecuteResult{Output: out}, nil
}

// classify : un 4xx de l'API ne se corrigera pas en retentant.
func classify(err error) error {
	var se *apiclient.StatusError
	if errors.As(err, &se) && !se.Retryable() {
		return temporal.NewNonRetryableApplicationError(se.Error(), "APIClientError", err)
	}
	return err
}
