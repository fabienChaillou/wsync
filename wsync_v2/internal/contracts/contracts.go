// Package contracts est le SEUL point de couplage entre le serveur HTTP et le worker.
// Aucune dépendance externe : seulement des noms de workflows et des structs d'input.
// (Dans deux dépôts séparés, ce package devient un petit module Go partagé.)
package contracts

const (
	TaskQueue = "workspace-sync"

	SwitchBranchWorkflow         = "SwitchBranchWorkflow"
	CopyTfstateAndTfvarsWorkflow = "CopyTfstateAndTfvarsWorkflow"
	GitPullWorkflow              = "GitPullWorkflow"
)

type GitPullInput struct {
	WorkspaceID string `json:"workspaceId"`
	RepoURL     string `json:"repoUrl"`
	Branch      string `json:"branch"`
	Directory   string `json:"directory"`
}

type SwitchBranchInput struct {
	WorkspaceID string `json:"workspaceId"`
	RepoURL     string `json:"repoUrl"`
	FromBranch  string `json:"fromBranch"`
	ToBranch    string `json:"toBranch"`
	Directory   string `json:"directory"`
	// PullAfter : si true, le workflow lance GitPullWorkflow en enfant à la fin.
	// Mis à false quand le handler enchaîne lui-même les 3 workflows,
	// pour éviter de faire plusieurs git pull.
	PullAfter bool `json:"pullAfter"`
}

type CopyTfstateAndTfvarsInput struct {
	WorkspaceID   string `json:"workspaceId"`
	RepoURL       string `json:"repoUrl"`
	Branch        string `json:"branch"`
	FromDirectory string `json:"fromDirectory"`
	ToDirectory   string `json:"toDirectory"`
	PullAfter     bool   `json:"pullAfter"`
}
