package httpapi

import (
	"github.com/google/uuid"

	"github.com/fabienChaillou/platform/api/internal/model"
	"github.com/fabienChaillou/platform/shared/contracts"
)

// ---- Namespace ----

type NamespaceCreate struct {
	Name        string `json:"name" minLength:"1" maxLength:"255" pattern:"^[a-zA-Z0-9._-]+$"`
	Description string `json:"description,omitempty"`
}

type NamespacePatch struct {
	Description *string `json:"description,omitempty"`
}

var NamespaceResource = Resource[model.Namespace, NamespaceCreate, NamespacePatch]{
	Singular: "namespace", Plural: "namespaces", Tag: "Namespaces",
	New: func(c NamespaceCreate) model.Namespace {
		return model.Namespace{Name: c.Name, Description: c.Description}
	},
	Apply: func(m *model.Namespace, p NamespacePatch) {
		setIf(&m.Description, p.Description)
	},
}

// ---- Workspace ----

type WorkspaceCreate struct {
	Name        string    `json:"name" minLength:"1" maxLength:"255"`
	Description string    `json:"description,omitempty"`
	NamespaceID uuid.UUID `json:"namespace_id" format:"uuid"`
}

var WorkspaceResource = Resource[model.Workspace, WorkspaceCreate, contracts.WorkspacePatch]{
	Singular: "workspace", Plural: "workspaces", Tag: "Workspaces",
	New: func(c WorkspaceCreate) model.Workspace {
		return model.Workspace{
			Name: c.Name, Description: c.Description,
			NamespaceID: c.NamespaceID, Status: contracts.WorkspaceIdle,
		}
	},
	Apply: func(m *model.Workspace, p contracts.WorkspacePatch) {
		setIf(&m.Name, p.Name)
		setIf(&m.Description, p.Description)
		setIf(&m.Status, p.Status)
	},
}

// ---- Variable ----

type VariableCreate struct {
	WorkspaceID uuid.UUID `json:"workspace_id" format:"uuid"`
	Key         string    `json:"key" minLength:"1" maxLength:"255"`
	Value       string    `json:"value"`
	Sensitive   bool      `json:"sensitive,omitempty"`
}

type VariablePatch struct {
	Value     *string `json:"value,omitempty"`
	Sensitive *bool   `json:"sensitive,omitempty"`
}

var VariableResource = Resource[model.Variable, VariableCreate, VariablePatch]{
	Singular: "variable", Plural: "variables", Tag: "Variables",
	New: func(c VariableCreate) model.Variable {
		return model.Variable{WorkspaceID: c.WorkspaceID, Key: c.Key, Value: c.Value, Sensitive: c.Sensitive}
	},
	Apply: func(m *model.Variable, p VariablePatch) {
		setIf(&m.Value, p.Value)
		setIf(&m.Sensitive, p.Sensitive)
	},
}

// ---- Action ----
// La création passe par POST /workspaces/{id}/actions (démarre un workflow),
// donc le POST générique est désactivé. Le PATCH est utilisé par le worker.

var ActionResource = Resource[model.Action, struct{}, contracts.ActionPatch]{
	Singular: "action", Plural: "actions", Tag: "Actions",
	Disable: map[Op]bool{OpCreate: true},
	New:     func(struct{}) model.Action { return model.Action{} },
	Apply: func(m *model.Action, p contracts.ActionPatch) {
		setIf(&m.Status, p.Status)
		setIf(&m.Error, p.Error)
		setIf(&m.Output, p.Output)
	},
}

// setIf copie *src dans *dst si src n'est pas nil (sémantique PATCH).
func setIf[T any](dst *T, src *T) {
	if src != nil {
		*dst = *src
	}
}
