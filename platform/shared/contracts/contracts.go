// Package contracts contient les types échangés entre l'API et le worker.
// Aucune dépendance externe : ce module doit rester léger et stable.
package contracts

// ActionType est le type d'opération exécutée sur un workspace.
type ActionType string

const (
	ActionPlan    ActionType = "plan"
	ActionApply   ActionType = "apply"
	ActionDestroy ActionType = "destroy"
)

// ActionStatus est le cycle de vie d'une action.
type ActionStatus string

const (
	ActionPending   ActionStatus = "pending"
	ActionRunning   ActionStatus = "running"
	ActionSucceeded ActionStatus = "succeeded"
	ActionFailed    ActionStatus = "failed"
)

// IsTerminal indique si l'action ne bougera plus.
func (s ActionStatus) IsTerminal() bool {
	return s == ActionSucceeded || s == ActionFailed
}

// WorkspaceStatus est l'état courant d'un workspace.
type WorkspaceStatus string

const (
	WorkspaceIdle     WorkspaceStatus = "idle"
	WorkspaceBusy     WorkspaceStatus = "busy"
	WorkspaceErrored  WorkspaceStatus = "errored"
	WorkspaceArchived WorkspaceStatus = "archived"
)

// ActionPatch est le corps de PATCH /v2/actions/{id}.
// Les champs nil ne sont pas modifiés.
type ActionPatch struct {
	Status *ActionStatus `json:"status,omitempty" enum:"pending,running,succeeded,failed"`
	Error  *string       `json:"error,omitempty"`
	Output *string       `json:"output,omitempty"`
}

// WorkspacePatch est le corps de PATCH /v2/workspaces/{id}.
type WorkspacePatch struct {
	Name        *string          `json:"name,omitempty"`
	Description *string          `json:"description,omitempty"`
	Status      *WorkspaceStatus `json:"status,omitempty" enum:"idle,busy,errored,archived"`
}

// Ptr est un petit helper pour construire les patchs.
func Ptr[T any](v T) *T { return &v }
