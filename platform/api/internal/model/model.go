// Package model contient les entités GORM (couche persistance).
package model

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/fabienChaillou/platform/shared/contracts"
)

// Base est embarqué dans toutes les tables : UUID + timestamps + soft delete.
type Base struct {
	ID        uuid.UUID      `gorm:"type:uuid;primaryKey" json:"id" format:"uuid"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"` // jamais exposé : les lignes supprimées ne sortent pas
}

// BeforeCreate génère l'UUID côté Go (portable Postgres / SQLite pour les tests).
func (b *Base) BeforeCreate(*gorm.DB) error {
	if b.ID == uuid.Nil {
		b.ID = uuid.New()
	}
	return nil
}

// Namespace correspond à un namespace Temporal.
type Namespace struct {
	Base
	Name        string `gorm:"uniqueIndex;not null" json:"name"`
	Description string `json:"description"`
}

// Workspace appartient à un namespace.
type Workspace struct {
	Base
	Name        string                    `gorm:"not null" json:"name"`
	Description string                    `json:"description"`
	Status      contracts.WorkspaceStatus `gorm:"not null" json:"status"`
	NamespaceID uuid.UUID                 `gorm:"type:uuid;not null;index" json:"namespace_id" format:"uuid"`
	Namespace   *Namespace                `gorm:"constraint:OnDelete:RESTRICT" json:"-"`
}

// Variable est une variable d'un workspace (clé unique par workspace).
type Variable struct {
	Base
	WorkspaceID uuid.UUID  `gorm:"type:uuid;not null;uniqueIndex:idx_variable_ws_key" json:"workspace_id" format:"uuid"`
	Workspace   *Workspace `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Key         string     `gorm:"not null;uniqueIndex:idx_variable_ws_key" json:"key"`
	Value       string     `json:"value"`
	Sensitive   bool       `json:"sensitive"`
}

// Action est une exécution (plan/apply/destroy) d'un workspace via Temporal.
type Action struct {
	Base
	WorkspaceID uuid.UUID              `gorm:"type:uuid;not null;index" json:"workspace_id" format:"uuid"`
	Workspace   *Workspace             `gorm:"constraint:OnDelete:CASCADE" json:"-"`
	Type        contracts.ActionType   `gorm:"not null" json:"type"`
	Status      contracts.ActionStatus `gorm:"not null;index" json:"status"`
	WorkflowID  string                 `json:"workflow_id,omitempty"`
	RunID       string                 `json:"run_id,omitempty"`
	Error       string                 `gorm:"type:text" json:"error,omitempty"`
	Output      string                 `gorm:"type:text" json:"output,omitempty"`
}

// All liste les modèles pour l'AutoMigrate (ordre = dépendances FK).
func All() []any {
	return []any{&Namespace{}, &Workspace{}, &Variable{}, &Action{}}
}
