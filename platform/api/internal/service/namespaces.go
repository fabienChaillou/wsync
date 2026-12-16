package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/fabienChaillou/platform/api/internal/model"
	"github.com/fabienChaillou/platform/api/internal/repository"
)

// NamespaceSyncer est implémenté par temporal.Registry.
type NamespaceSyncer interface {
	Sync(namespaces []string) error
}

// NamespaceSync recopie la table namespaces dans le registre Temporal.
type NamespaceSync struct {
	store  repository.Store[model.Namespace]
	syncer NamespaceSyncer
	log    *slog.Logger
}

func NewNamespaceSync(store repository.Store[model.Namespace], syncer NamespaceSyncer, log *slog.Logger) *NamespaceSync {
	return &NamespaceSync{store: store, syncer: syncer, log: log}
}

// Run fait une synchronisation complète.
func (s *NamespaceSync) Run(ctx context.Context) error {
	const page = 100
	var names []string
	for offset := 0; ; offset += page {
		items, _, err := s.store.List(ctx, repository.Query{Limit: page, Offset: offset})
		if err != nil {
			return err
		}
		for _, ns := range items {
			names = append(names, ns.Name)
		}
		if len(items) < page {
			break
		}
	}
	return s.syncer.Sync(names)
}

// Loop resynchronise périodiquement (utile si plusieurs réplicas d'API).
func (s *NamespaceSync) Loop(ctx context.Context, every time.Duration) {
	if every <= 0 {
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.Run(ctx); err != nil {
				s.log.Warn("namespace sync failed", "err", err)
			}
		}
	}
}

// SyncingNamespaceStore décore un Store pour resynchroniser Temporal après
// chaque mutation (Open/Closed : le CRUD générique n'est pas modifié).
type SyncingNamespaceStore struct {
	repository.Store[model.Namespace]
	sync *NamespaceSync
}

func NewSyncingNamespaceStore(inner repository.Store[model.Namespace], sync *NamespaceSync) *SyncingNamespaceStore {
	return &SyncingNamespaceStore{Store: inner, sync: sync}
}

func (s *SyncingNamespaceStore) Create(ctx context.Context, m *model.Namespace) error {
	if err := s.Store.Create(ctx, m); err != nil {
		return err
	}
	s.resync(ctx)
	return nil
}

func (s *SyncingNamespaceStore) Update(ctx context.Context, m *model.Namespace) error {
	if err := s.Store.Update(ctx, m); err != nil {
		return err
	}
	s.resync(ctx)
	return nil
}

func (s *SyncingNamespaceStore) Delete(ctx context.Context, id uuid.UUID) error {
	if err := s.Store.Delete(ctx, id); err != nil {
		return err
	}
	s.resync(ctx)
	return nil
}

// La mutation DB a réussi : un échec de sync est loggé, la boucle rattrapera.
func (s *SyncingNamespaceStore) resync(ctx context.Context) {
	if err := s.sync.Run(ctx); err != nil {
		s.sync.log.Warn("namespace sync after mutation failed", "err", err)
	}
}
