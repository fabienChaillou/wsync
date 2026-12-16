// Package service contient la logique métier qui combine DB et Temporal.
package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/fabienChaillou/platform/api/internal/model"
	"github.com/fabienChaillou/platform/api/internal/repository"
	"github.com/fabienChaillou/platform/api/pkg/temporal"
	"github.com/fabienChaillou/platform/shared/contracts"
	"github.com/fabienChaillou/platform/shared/workflows"
)

// ErrWorkflowStart signale un échec côté Temporal (→ 502).
var ErrWorkflowStart = errors.New("workflow start failed")

// ActionService : lit un workspace en DB, crée l'action, démarre le workflow.
type ActionService struct {
	workspaces repository.Store[model.Workspace]
	namespaces repository.Store[model.Namespace]
	actions    repository.Store[model.Action]
	starter    temporal.Starter
}

func NewActionService(
	workspaces repository.Store[model.Workspace],
	namespaces repository.Store[model.Namespace],
	actions repository.Store[model.Action],
	starter temporal.Starter,
) *ActionService {
	return &ActionService{workspaces: workspaces, namespaces: namespaces, actions: actions, starter: starter}
}

// Run démarre une action sur un workspace.
func (s *ActionService) Run(ctx context.Context, workspaceID uuid.UUID, t contracts.ActionType) (*model.Action, error) {
	ws, err := s.workspaces.Get(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("workspace: %w", err)
	}
	ns, err := s.namespaces.Get(ctx, ws.NamespaceID)
	if err != nil {
		return nil, fmt.Errorf("namespace: %w", err)
	}

	action := &model.Action{WorkspaceID: ws.ID, Type: t, Status: contracts.ActionPending}
	if err := s.actions.Create(ctx, action); err != nil {
		return nil, fmt.Errorf("create action: %w", err)
	}

	def := workflows.MustLookup(workflows.RunAction)
	exec, err := s.starter.Start(ctx, ns.Name, temporal.StartRequest{
		ID:       workflows.ActionWorkflowID(action.ID.String()),
		Workflow: def,
		Args: []any{workflows.RunActionInput{
			ActionID:    action.ID.String(),
			WorkspaceID: ws.ID.String(),
			Namespace:   ns.Name,
			Type:        t,
		}},
	})
	if err != nil {
		action.Status = contracts.ActionFailed
		action.Error = err.Error()
		_ = s.actions.Update(ctx, action) // best effort : l'erreur principale est le start
		return nil, errors.Join(ErrWorkflowStart, err)
	}

	action.WorkflowID, action.RunID = exec.WorkflowID, exec.RunID
	if err := s.actions.Update(ctx, action); err != nil {
		return nil, fmt.Errorf("update action: %w", err)
	}
	return action, nil
}
