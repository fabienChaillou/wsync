// Package contracts est le SEUL point de couplage entre le serveur HTTP et le worker.
// Aucune dépendance externe : seulement des noms de workflows et des structs d'input.
// (Dans deux dépôts séparés, ce package devient un petit module Go partagé.)
package contracts

const (
	TaskQueue = "workspace-sync"

	SwitchBranchWorkflow         = "SwitchBranchWorkflow"
	CopyTfstateAndTfvarsWorkflow = "CopyTfstateAndTfvarsWorkflow"
	GitPullWorkflow              = "GitPullWorkflow"

	// UpdateWorkspaceWorkflow : workflow parent qui enchaîne les workflows ci-dessus
	// et expose leur avancement via la query ProgressQuery.
	UpdateWorkspaceWorkflow = "UpdateWorkspaceWorkflow"
	ProgressQuery           = "progress"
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

// SyncPlan : input du workflow parent. Un champ nil = étape non lancée.
// L'ordre d'exécution est toujours SwitchBranch → CopyTf → GitPull.
type SyncPlan struct {
	SwitchBranch *SwitchBranchInput         `json:"switchBranch,omitempty"`
	CopyTf       *CopyTfstateAndTfvarsInput `json:"copyTf,omitempty"`
	GitPull      *GitPullInput              `json:"gitPull,omitempty"`
}

// Statuts d'une étape.
const (
	StepPending   = "pending"
	StepRunning   = "running"
	StepSucceeded = "succeeded"
	StepFailed    = "failed"
	StepSkipped   = "skipped"
)

// StepStatus : état d'un workflow enfant, renvoyé par la query et par le résultat du parent.
type StepStatus struct {
	Workflow string `json:"workflow"`
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
}
