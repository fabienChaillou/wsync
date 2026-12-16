// Package shared contient tout ce que l'API et le worker doivent partager :
// noms de task queues, signaux, queries, types d'entrée/sortie.
package shared

import (
	"strings"

	"go.temporal.io/sdk/temporal"
)

const (
	// Un seul namespace pour toutes les équipes.
	Namespace = "workflows"

	// Task queue par défaut, partagée par toutes les équipes.
	DefaultTaskQueue = "default"
	// Task queue optionnelle pour les gros consommateurs.
	HeavyTaskQueue = "heavy"

	WorkflowDeploy = "DeployWorkflow"

	SignalApprove = "approve"
	QueryStatus   = "status"
)

// TeamKey est le search attribute qui permet de filtrer par équipe dans l'UI :
//
//	Team="team-a"
var TeamKey = temporal.NewSearchAttributeKeyKeyword("Team")

// WorkflowID construit l'ID Temporal à partir de l'équipe authentifiée.
// Comme l'équipe vient toujours de l'authentification, une équipe ne peut
// jamais viser le workflow d'une autre.
func WorkflowID(team, id string) string {
	return team + "/" + id
}

// LocalID retire le préfixe d'équipe pour renvoyer l'ID « métier » au client.
func LocalID(team, workflowID string) string {
	return strings.TrimPrefix(workflowID, team+"/")
}

type DeployInput struct {
	Team    string `json:"team"`
	Env     string `json:"env"`
	Version string `json:"version"`
}

type DeployStatus struct {
	Step     string `json:"step"`
	Approved bool   `json:"approved"`
}
