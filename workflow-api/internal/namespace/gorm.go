package namespace

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/example/workflow-api/internal/platform/database"
)

// Model est la ligne de la table namespace.
type Model struct {
	ID        string `gorm:"type:uuid;primaryKey"`
	Name      string `gorm:"not null;uniqueIndex"`
	TaskQueue string `gorm:"not null"`
	CreatedAt time.Time
}

func (Model) TableName() string { return "namespace" }

// Store implémente Repository.
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

var _ Repository = (*Store)(nil)

func (s *Store) Create(ctx context.Context, n Namespace) error {
	m := Model(n)
	return database.Error(s.db.WithContext(ctx).Create(&m).Error)
}

func (s *Store) List(ctx context.Context) ([]Namespace, error) {
	var rows []Model
	if err := s.db.WithContext(ctx).Order("name").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]Namespace, len(rows))
	for i, m := range rows {
		out[i] = Namespace(m)
	}
	return out, nil
}

// FindByName sert aux autres fonctionnalités (variable, workflow).
func (s *Store) FindByName(ctx context.Context, name string) (Namespace, error) {
	var m Model
	err := s.db.WithContext(ctx).First(&m, "name = ?", name).Error
	return Namespace(m), database.Error(err)
}
