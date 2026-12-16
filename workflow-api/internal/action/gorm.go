package action

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/example/workflow-api/internal/platform/database"
)

// Model est la ligne de la table action.
type Model struct {
	ID           string `gorm:"type:uuid;primaryKey"`
	Name         string `gorm:"not null;uniqueIndex"`
	WorkflowType string `gorm:"not null"`
	Description  string
	CreatedAt    time.Time
}

func (Model) TableName() string { return "action" }

// Store implémente Repository.
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

var _ Repository = (*Store)(nil)

func (s *Store) Create(ctx context.Context, a Action) error {
	m := Model(a)
	return database.Error(s.db.WithContext(ctx).Create(&m).Error)
}

func (s *Store) List(ctx context.Context) ([]Action, error) {
	var rows []Model
	if err := s.db.WithContext(ctx).Order("name").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Action, len(rows))
	for i, m := range rows {
		out[i] = Action(m)
	}
	return out, nil
}

// FindByName sert aux autres fonctionnalités (workflow).
func (s *Store) FindByName(ctx context.Context, name string) (Action, error) {
	var m Model
	err := s.db.WithContext(ctx).First(&m, "name = ?", name).Error
	return Action(m), database.Error(err)
}
