// Package contracts est le contrat partagé entre l'API et l'application worker.
// Il ne contient ni logique ni dépendance.
//
// Des workflows déjà lancés utilisent l'ancien format : n'ajouter que des champs
// optionnels, ne jamais en renommer ou en supprimer.
package contracts

import "encoding/json"

// StartInput est l'entrée commune de tous les workflows lancés par l'API.
type StartInput struct {
	WorkflowID string            `json:"workflowId"`
	Action     string            `json:"action"`
	Params     json.RawMessage   `json:"params,omitempty"`
	Variables  map[string]string `json:"variables,omitempty"`
	// Secrets associe un nom de variable à son chemin dans Vault. Le worker lit
	// la valeur lui-même : elle n'apparaît jamais dans l'historique Temporal.
	Secrets map[string]string `json:"secrets,omitempty"`
}
