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

// Step : un workflow à lancer et son input.
type Step struct {
	Workflow string
	Input    any
}

// Plan compare l'état du workspace AVANT et APRÈS la mise à jour en base
// et décide quels workflows lancer. Fonction pure, sans effet de bord.
//
//   - rien ne change sur branche/dossier → comportement historique : GitPull seul
//   - branche seule                       → SwitchBranch (qui enchaîne GitPull)
//   - dossier seul                        → CopyTfstateAndTfvars (qui enchaîne GitPull)
//   - les deux                            → SwitchBranch → CopyTfstateAndTfvars → GitPull
func Plan(before, after Workspace) []Step {
	branchChanged := before.VCSBranch != after.VCSBranch
	dirChanged := before.VCSDirectory != after.VCSDirectory

	// Cas historique : on ne change RIEN par rapport à l'existant.
	if !branchChanged && !dirChanged {
		return []Step{gitPull(after)}
	}

	// Quand les deux changent, c'est le serveur qui fait le pull final
	// (un seul pull au lieu de deux).
	both := branchChanged && dirChanged

	var steps []Step
	if branchChanged {
		steps = append(steps, Step{
			Workflow: contracts.SwitchBranchWorkflow,
			Input: contracts.SwitchBranchInput{
				WorkspaceID: after.ID,
				RepoURL:     after.RepoURL,
				FromBranch:  before.VCSBranch,
				ToBranch:    after.VCSBranch,
				Directory:   before.VCSDirectory,
				PullAfter:   !both,
			},
		})
	}
	if dirChanged {
		steps = append(steps, Step{
			Workflow: contracts.CopyTfstateAndTfvarsWorkflow,
			Input: contracts.CopyTfstateAndTfvarsInput{
				WorkspaceID:   after.ID,
				RepoURL:       after.RepoURL,
				Branch:        after.VCSBranch, // la copie se fait sur la (nouvelle) branche
				FromDirectory: before.VCSDirectory,
				ToDirectory:   after.VCSDirectory,
				PullAfter:     !both,
			},
		})
	}
	if both {
		steps = append(steps, gitPull(after))
	}
	return steps
}

// gitPull construit l'input du workflow EXISTANT, exactement comme avant l'évolution.
func gitPull(ws Workspace) Step {
	return Step{
		Workflow: contracts.GitPullWorkflow,
		Input: contracts.GitPullInput{
			WorkspaceID: ws.ID,
			RepoURL:     ws.RepoURL,
			Branch:      ws.VCSBranch,
			Directory:   ws.VCSDirectory,
		},
	}
}

// ToSyncPlan convertit les étapes en input du workflow parent.
func ToSyncPlan(steps []Step) contracts.SyncPlan {
	var p contracts.SyncPlan
	for _, st := range steps {
		switch in := st.Input.(type) {
		case contracts.SwitchBranchInput:
			p.SwitchBranch = &in
		case contracts.CopyTfstateAndTfvarsInput:
			p.CopyTf = &in
		case contracts.GitPullInput:
			p.GitPull = &in
		}
	}
	return p
}
