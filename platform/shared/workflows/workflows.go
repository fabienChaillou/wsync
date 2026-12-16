// Package workflows est le catalogue des workflows Temporal partagé entre
// l'API (qui les démarre par leur nom) et le worker (qui les implémente).
//
// Règle : un workflow n'existe que s'il est déclaré ici. L'API ne connaît
// que Name + TaskQueue + types d'entrée/sortie, jamais l'implémentation.
package workflows

import (
	"sort"

	"github.com/fabienChaillou/platform/shared/contracts"
)

// TaskQueue identifie une file de tâches Temporal.
type TaskQueue string

const (
	TaskQueueActions     TaskQueue = "actions"
	TaskQueueMaintenance TaskQueue = "maintenance"
)

// Name est le nom d'enregistrement d'un workflow dans Temporal.
type Name string

const (
	RunAction        Name = "RunActionWorkflow"
	CleanupWorkspace Name = "CleanupWorkspaceWorkflow"
)

// Definition associe un workflow à sa task queue.
type Definition struct {
	Name      Name
	TaskQueue TaskQueue
}

var catalog = map[Name]Definition{
	RunAction:        {Name: RunAction, TaskQueue: TaskQueueActions},
	CleanupWorkspace: {Name: CleanupWorkspace, TaskQueue: TaskQueueMaintenance},
}

// Lookup retourne la définition d'un workflow.
func Lookup(n Name) (Definition, bool) {
	d, ok := catalog[n]
	return d, ok
}

// MustLookup panique si le workflow n'est pas déclaré (erreur de programmation).
func MustLookup(n Name) Definition {
	d, ok := Lookup(n)
	if !ok {
		panic("workflows: unknown workflow " + string(n))
	}
	return d
}

// All retourne toutes les définitions, triées par nom.
func All() []Definition {
	out := make([]Definition, 0, len(catalog))
	for _, d := range catalog {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ByTaskQueue regroupe les définitions par task queue.
func ByTaskQueue() map[TaskQueue][]Definition {
	out := map[TaskQueue][]Definition{}
	for _, d := range All() {
		out[d.TaskQueue] = append(out[d.TaskQueue], d)
	}
	return out
}

// ActionWorkflowID donne un ID déterministe : un seul workflow par action.
func ActionWorkflowID(actionID string) string { return "action-" + actionID }

// RunActionInput est l'entrée de RunActionWorkflow.
// Pas de valeurs de variables ici : elles finiraient dans l'historique Temporal.
type RunActionInput struct {
	ActionID    string               `json:"action_id"`
	WorkspaceID string               `json:"workspace_id"`
	Namespace   string               `json:"namespace"`
	Type        contracts.ActionType `json:"type"`
}

// RunActionResult est la sortie de RunActionWorkflow.
type RunActionResult struct {
	Output string `json:"output"`
}

// CleanupWorkspaceInput est l'entrée de CleanupWorkspaceWorkflow.
type CleanupWorkspaceInput struct {
	WorkspaceID string `json:"workspace_id"`
}
