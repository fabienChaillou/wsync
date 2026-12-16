package workflow

import (
	"context"
	"encoding/json"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/example/workflow-api/internal/action"
	"github.com/example/workflow-api/internal/namespace"
	"github.com/example/workflow-api/internal/platform/database"
)

// Model est la ligne de la table workflow.
type Model struct {
	ID          string `gorm:"type:uuid;primaryKey"`
	NamespaceID string `gorm:"type:uuid;not null;index"`
	ActionID    string `gorm:"type:uuid;not null"`
	// L'index partiel garde la recherche des demandes en attente rapide.
	Status    string    `gorm:"not null"`
	Params    []byte    `gorm:"type:jsonb"`
	CreatedAt time.Time `gorm:"index:idx_workflow_pending,where:status = 'pending'"`

	Namespace namespace.Model
	Action    action.Model
}

func (Model) TableName() string { return "workflow" }

func (m Model) toDomain() Workflow {
	return Workflow{
		ID: m.ID, Status: Status(m.Status), Params: json.RawMessage(m.Params), CreatedAt: m.CreatedAt,
		Namespace: namespace.Namespace(m.Namespace), Action: action.Action(m.Action),
	}
}

// Store implémente Repository.
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

var _ Repository = (*Store)(nil)

func (s *Store) Create(ctx context.Context, w Workflow) error {
	m := Model{
		ID: w.ID, NamespaceID: w.Namespace.ID, ActionID: w.Action.ID,
		Status: string(w.Status), Params: w.Params, CreatedAt: w.CreatedAt,
	}
	return database.Error(s.db.WithContext(ctx).Omit(clause.Associations).Create(&m).Error)
}

func (s *Store) Find(ctx context.Context, namespaceID, id string) (Workflow, error) {
	var m Model
	err := s.withRelations(ctx).First(&m, "workflow.id = ? AND workflow.namespace_id = ?", id, namespaceID).Error
	return m.toDomain(), database.Error(err)
}

func (s *Store) MarkStarted(ctx context.Context, id string) error {
	return s.db.WithContext(ctx).Model(&Model{}).Where("id = ?", id).Update("status", string(Started)).Error
}

func (s *Store) ListPending(ctx context.Context, before time.Time, limit int) ([]Workflow, error) {
	var rows []Model
	err := s.withRelations(ctx).Where("workflow.status = ? AND workflow.created_at < ?", string(Pending), before).
		Order("workflow.created_at").Limit(limit).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]Workflow, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out, nil
}

func (s *Store) withRelations(ctx context.Context) *gorm.DB {
	return s.db.WithContext(ctx).Joins("Namespace").Joins("Action")
}
