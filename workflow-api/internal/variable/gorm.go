package variable

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/example/workflow-api/internal/namespace"
	"github.com/example/workflow-api/internal/platform/database"
)

// Model est la ligne de la table variable.
type Model struct {
	NamespaceID string `gorm:"type:uuid;primaryKey"`
	Key         string `gorm:"primaryKey"`
	Value       string `gorm:"not null"`
	Secret      bool   `gorm:"not null"`
	UpdatedAt   time.Time

	Namespace namespace.Model // clé étrangère
}

func (Model) TableName() string { return "variable" }

// Store implémente Repository.
type Store struct{ db *gorm.DB }

func NewStore(db *gorm.DB) *Store { return &Store{db: db} }

var _ Repository = (*Store)(nil)

func (s *Store) Save(ctx context.Context, v Variable) error {
	m := Model{NamespaceID: v.NamespaceID, Key: v.Key, Value: v.Value, Secret: v.Secret}
	err := s.db.WithContext(ctx).Omit(clause.Associations).
		Clauses(clause.OnConflict{UpdateAll: true}).Create(&m).Error
	return database.Error(err)
}

func (s *Store) List(ctx context.Context, namespaceID string) ([]Variable, error) {
	var rows []Model
	if err := s.db.WithContext(ctx).Order("key").Find(&rows, "namespace_id = ?", namespaceID).Error; err != nil {
		return nil, err
	}
	out := make([]Variable, len(rows))
	for i, m := range rows {
		out[i] = Variable{NamespaceID: m.NamespaceID, Key: m.Key, Value: m.Value, Secret: m.Secret}
	}
	return out, nil
}
