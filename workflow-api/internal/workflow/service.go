// Package workflow lance des workflows Temporal et garde la trace de chaque
// lancement. Les workflows eux-mêmes vivent dans l'application worker.
package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/example/workflow-api/contracts"
	"github.com/example/workflow-api/internal/action"
	"github.com/example/workflow-api/internal/namespace"
	"github.com/example/workflow-api/internal/variable"
)

type Status string

const (
	Pending Status = "pending" // enregistré, pas encore accepté par Temporal
	Started Status = "started" // accepté par Temporal
)

// Workflow est une demande de lancement, avec sa destination.
type Workflow struct {
	ID        string
	Status    Status
	Params    json.RawMessage
	CreatedAt time.Time
	Namespace namespace.Namespace
	Action    action.Action
}

// Les interfaces ci-dessous décrivent ce dont le service a besoin, rien de plus.

type Repository interface {
	Create(ctx context.Context, w Workflow) error
	Find(ctx context.Context, namespaceID, id string) (Workflow, error)
	MarkStarted(ctx context.Context, id string) error
	// ListPending renvoie les plus anciens lancements en attente créés avant before.
	ListPending(ctx context.Context, before time.Time, limit int) ([]Workflow, error)
}

type NamespaceFinder interface {
	FindByName(ctx context.Context, name string) (namespace.Namespace, error)
}

type ActionFinder interface {
	FindByName(ctx context.Context, name string) (action.Action, error)
}

type VariableLister interface {
	List(ctx context.Context, namespaceID string) ([]variable.Variable, error)
}

// Starter lance un workflow. Lancer deux fois le même doit être sans effet.
type Starter interface {
	Start(ctx context.Context, w Workflow, in contracts.StartInput) error
}

// Deps regroupe les dépendances du service.
type Deps struct {
	Workflows  Repository
	Namespaces NamespaceFinder
	Actions    ActionFinder
	Variables  VariableLister
	Starter    Starter
	NewID      func() string
	Now        func() time.Time
}

type Service struct{ Deps }

func NewService(d Deps) *Service { return &Service{d} }

// Launch enregistre la demande puis la transmet à Temporal. Si Temporal est
// indisponible, la demande reste Pending et Relaunch la reprendra.
func (s *Service) Launch(ctx context.Context, ns, actionName string, params json.RawMessage) (Workflow, error) {
	n, err := s.Namespaces.FindByName(ctx, ns)
	if err != nil {
		return Workflow{}, fmt.Errorf("namespace %q: %w", ns, err)
	}
	a, err := s.Actions.FindByName(ctx, actionName)
	if err != nil {
		return Workflow{}, fmt.Errorf("action %q: %w", actionName, err)
	}
	w := Workflow{ID: s.NewID(), Status: Pending, Params: params, CreatedAt: s.Now(), Namespace: n, Action: a}
	if err := s.Workflows.Create(ctx, w); err != nil {
		return Workflow{}, err
	}
	if err := s.start(ctx, &w); err != nil {
		slog.WarnContext(ctx, "lancement différé", "workflow", w.ID, "err", err)
	}
	return w, nil
}

func (s *Service) Get(ctx context.Context, ns, id string) (Workflow, error) {
	n, err := s.Namespaces.FindByName(ctx, ns)
	if err != nil {
		return Workflow{}, err
	}
	return s.Workflows.Find(ctx, n.ID, id)
}

// Relaunch reprend les demandes en attente depuis plus de minAge. Plusieurs
// instances de l'API peuvent l'exécuter en même temps, car Start est idempotent.
func (s *Service) Relaunch(ctx context.Context, minAge time.Duration) error {
	pending, err := s.Workflows.ListPending(ctx, s.Now().Add(-minAge), 100)
	if err != nil {
		return err
	}
	var failed []error
	for _, w := range pending {
		if err := s.start(ctx, &w); err != nil {
			failed = append(failed, fmt.Errorf("workflow %s: %w", w.ID, err))
		}
	}
	return errors.Join(failed...)
}

func (s *Service) start(ctx context.Context, w *Workflow) error {
	vars, err := s.Variables.List(ctx, w.Namespace.ID)
	if err != nil {
		return err
	}
	in := contracts.StartInput{
		WorkflowID: w.ID, Action: w.Action.Name, Params: w.Params,
		Variables: map[string]string{}, Secrets: map[string]string{},
	}
	for _, v := range vars {
		if v.Secret {
			in.Secrets[v.Key] = v.Value // chemin Vault
		} else {
			in.Variables[v.Key] = v.Value
		}
	}
	if err := s.Starter.Start(ctx, *w, in); err != nil {
		return err
	}
	if err := s.Workflows.MarkStarted(ctx, w.ID); err != nil {
		return err
	}
	w.Status = Started
	return nil
}
