package httpapi

import (
	"github.com/danielgtaylor/huma/v2"

	"github.com/fabienChaillou/platform/api/internal/model"
	"github.com/fabienChaillou/platform/api/internal/repository"
	"github.com/fabienChaillou/platform/api/pkg/temporal"
)

// Deps regroupe les ports nécessaires aux handlers v2.
type Deps struct {
	Namespaces repository.Store[model.Namespace]
	Workspaces repository.Store[model.Workspace]
	Variables  repository.Store[model.Variable]
	Actions    repository.Store[model.Action]
	Runner     ActionRunner
	Workflows  temporal.Reader
}

// Register enregistre toutes les routes sur api (typiquement le groupe /v2).
func Register(api huma.API, d Deps) {
	RegisterCRUD(api, d.Namespaces, NamespaceResource)
	RegisterCRUD(api, d.Workspaces, WorkspaceResource)
	RegisterCRUD(api, d.Variables, VariableResource)
	RegisterCRUD(api, d.Actions, ActionResource)

	RegisterChildList(api, d.Variables, "workspaces", "variables", "workspace_id", "Variables")
	RegisterChildList(api, d.Actions, "workspaces", "actions", "workspace_id", "Actions")

	RegisterRunAction(api, d.Runner)
	RegisterWorkflowStatus(api, d.Workflows)
}
