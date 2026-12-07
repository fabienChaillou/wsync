package wsync

import (
	"context"
	"errors"
	"fmt"
)

// ErrNotFound est renvoyé par le repository quand le workspace n'existe pas.
var ErrNotFound = errors.New("workspace not found")

// UpdateRequest : inputs reçus par l'endpoint (ajoute ici tes champs existants).
// Une valeur vide = champ non modifié.
type UpdateRequest struct {
	VCSBranch    string
	VCSDirectory string
}

// Ports : définis côté consommateur, implémentés dans internal/adapters.
type WorkspaceRepository interface {
	Get(ctx context.Context, id string) (Workspace, error)
	// Update = ta logique EXISTANTE de mise à jour ; renvoie l'état après mise à jour.
	Update(ctx context.Context, id string, req UpdateRequest) (Workspace, error)
}

// WorkflowRunner démarre un workflow ET attend sa fin (exécution séquentielle).
type WorkflowRunner interface {
	Run(ctx context.Context, workflowID, workflow string, input any) error
}

type Service struct {
	Repo   WorkspaceRepository
	Runner WorkflowRunner
}

// UpdateAndSync = le flux existant + la stratégie :
//
//  1. [NOUVEAU]  lire l'état actuel (avant mise à jour) pour pouvoir comparer
//  2. [EXISTANT] mettre à jour le workspace en base
//  3. [NOUVEAU]  calculer les workflows à lancer (Plan)
//  4. [EXISTANT, généralisé] lancer les workflows, un par un
func (s *Service) UpdateAndSync(ctx context.Context, id string, req UpdateRequest) ([]string, error) {
	before, err := s.Repo.Get(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("load workspace %s: %w", id, err)
	}

	after, err := s.Repo.Update(ctx, id, req)
	if err != nil {
		return nil, fmt.Errorf("update workspace %s: %w", id, err)
	}

	steps := Plan(before, after)
	done := make([]string, 0, len(steps))
	for _, st := range steps {
		wfID := fmt.Sprintf("%s-%s", after.ID, st.Workflow)
		if err := s.Runner.Run(ctx, wfID, st.Workflow, st.Input); err != nil {
			return done, fmt.Errorf("workflow %s: %w", st.Workflow, err)
		}
		done = append(done, st.Workflow)
	}
	return done, nil
}
