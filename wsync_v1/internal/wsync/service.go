package wsync

import (
	"context"
	"errors"
	"fmt"
)

// ErrNotFound est renvoyé par le repository quand le workspace n'existe pas.
var ErrNotFound = errors.New("workspace not found")

// Ports : définis côté consommateur, implémentés dans internal/adapters.

type WorkspaceRepository interface {
	Get(ctx context.Context, id string) (Workspace, error)
	UpdateVCS(ctx context.Context, id, branch, directory string) error
}

// WorkflowRunner démarre un workflow ET attend sa fin (exécution séquentielle).
type WorkflowRunner interface {
	Run(ctx context.Context, workflowID, workflow string, input any) error
}

type Service struct {
	Repo   WorkspaceRepository
	Runner WorkflowRunner
}

// Sync charge le workspace, calcule le plan, exécute les workflows un par un,
// puis enregistre la nouvelle branche / le nouveau dossier.
// Renvoie la liste des workflows exécutés.
func (s *Service) Sync(ctx context.Context, workspaceID string, req SyncRequest) ([]string, error) {
	ws, err := s.Repo.Get(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("load workspace %s: %w", workspaceID, err)
	}

	steps := Plan(ws, req)
	done := make([]string, 0, len(steps))

	for _, st := range steps {
		// ID déterministe : Temporal refuse un 2e workflow identique en cours
		// sur le même workspace (protection contre les requêtes concurrentes).
		id := fmt.Sprintf("%s-%s", ws.ID, st.Workflow)
		if err := s.Runner.Run(ctx, id, st.Workflow, st.Input); err != nil {
			return done, fmt.Errorf("workflow %s: %w", st.Workflow, err)
		}
		done = append(done, st.Workflow)
	}

	branch := orDefault(req.VCSBranch, ws.VCSBranch)
	dir := orDefault(req.VCSDirectory, ws.VCSDirectory)
	if branch != ws.VCSBranch || dir != ws.VCSDirectory {
		if err := s.Repo.UpdateVCS(ctx, ws.ID, branch, dir); err != nil {
			return done, fmt.Errorf("update workspace %s: %w", ws.ID, err)
		}
	}
	return done, nil
}
