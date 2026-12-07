// Package wsync contient la logique métier du serveur, sans Temporal, GORM ni Huma.
package wsync

import "example.com/wsync/internal/contracts"

// Workspace : vue métier de la ligne en base (indépendante du modèle GORM).
type Workspace struct {
	ID           string
	RepoURL      string
	VCSBranch    string
	VCSDirectory string
}

// SyncRequest : inputs de la requête HTTP. Une valeur vide = "pas de changement".
type SyncRequest struct {
	VCSBranch    string
	VCSDirectory string
}

// Step : un workflow à lancer et son input.
type Step struct {
	Workflow string
	Input    any
}

// Plan est une fonction pure : elle décide quels workflows lancer, et dans quel ordre.
func Plan(ws Workspace, req SyncRequest) []Step {
	targetBranch := orDefault(req.VCSBranch, ws.VCSBranch)
	targetDir := orDefault(req.VCSDirectory, ws.VCSDirectory)

	branchChanged := targetBranch != ws.VCSBranch
	dirChanged := targetDir != ws.VCSDirectory

	// Si les deux changent, c'est le handler qui fait le pull final,
	// sinon le workflow s'en charge lui-même en lançant un workflow enfant.
	pullInside := !(branchChanged && dirChanged)

	var steps []Step

	if branchChanged {
		steps = append(steps, Step{
			Workflow: contracts.SwitchBranchWorkflow,
			Input: contracts.SwitchBranchInput{
				WorkspaceID: ws.ID,
				RepoURL:     ws.RepoURL,
				FromBranch:  ws.VCSBranch,
				ToBranch:    targetBranch,
				Directory:   ws.VCSDirectory,
				PullAfter:   pullInside,
			},
		})
	}

	if dirChanged {
		steps = append(steps, Step{
			Workflow: contracts.CopyTfstateAndTfvarsWorkflow,
			Input: contracts.CopyTfstateAndTfvarsInput{
				WorkspaceID:   ws.ID,
				RepoURL:       ws.RepoURL,
				Branch:        targetBranch,
				FromDirectory: ws.VCSDirectory,
				ToDirectory:   targetDir,
				PullAfter:     pullInside,
			},
		})
	}

	// Aucun changement, ou les deux : on termine par un GitPull explicite.
	if !branchChanged && !dirChanged || !pullInside {
		steps = append(steps, Step{
			Workflow: contracts.GitPullWorkflow,
			Input: contracts.GitPullInput{
				WorkspaceID: ws.ID,
				RepoURL:     ws.RepoURL,
				Branch:      targetBranch,
				Directory:   targetDir,
			},
		})
	}

	return steps
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
