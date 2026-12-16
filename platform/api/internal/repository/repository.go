// Package repository fournit un repository générique GORM.
package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrNotFound         = errors.New("not found")
	ErrConflict         = errors.New("conflict")
	ErrInvalidReference = errors.New("invalid reference")
)

// Query décrit une pagination + des filtres d'égalité (colonnes fixées par le code, jamais par le client).
type Query struct {
	Limit  int
	Offset int
	Where  map[string]any
}

// Store est le port de persistance utilisé par les handlers et services.
type Store[M any] interface {
	Create(ctx context.Context, m *M) error
	Get(ctx context.Context, id uuid.UUID) (*M, error)
	List(ctx context.Context, q Query) ([]M, int64, error)
	Update(ctx context.Context, m *M) error
	Delete(ctx context.Context, id uuid.UUID) error
}

// Gorm implémente Store[M] pour n'importe quel modèle GORM.
type Gorm[M any] struct {
	db *gorm.DB
}

var _ Store[struct{}] = (*Gorm[struct{}])(nil)

func NewGorm[M any](db *gorm.DB) *Gorm[M] { return &Gorm[M]{db: db} }

func (r *Gorm[M]) Create(ctx context.Context, m *M) error {
	return mapErr(r.db.WithContext(ctx).Create(m).Error)
}

func (r *Gorm[M]) Get(ctx context.Context, id uuid.UUID) (*M, error) {
	var m M
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		return nil, mapErr(err)
	}
	return &m, nil
}

func (r *Gorm[M]) List(ctx context.Context, q Query) ([]M, int64, error) {
	filter := func(tx *gorm.DB) *gorm.DB {
		if len(q.Where) > 0 {
			tx = tx.Where(q.Where)
		}
		return tx
	}

	var total int64
	if err := r.db.WithContext(ctx).Model(new(M)).Scopes(filter).Count(&total).Error; err != nil {
		return nil, 0, mapErr(err)
	}

	items := make([]M, 0, q.Limit)
	err := r.db.WithContext(ctx).Scopes(filter).
		Order("created_at DESC").
		Limit(q.Limit).Offset(q.Offset).
		Find(&items).Error
	if err != nil {
		return nil, 0, mapErr(err)
	}
	return items, total, nil
}

// Update sauvegarde toutes les colonnes (le modèle doit venir d'un Get).
// Omit(clause.Associations) : on ne touche jamais aux relations chargées.
func (r *Gorm[M]) Update(ctx context.Context, m *M) error {
	return mapErr(r.db.WithContext(ctx).Omit(clause.Associations).Save(m).Error)
}

// Delete fait un soft delete (deleted_at).
func (r *Gorm[M]) Delete(ctx context.Context, id uuid.UUID) error {
	res := r.db.WithContext(ctx).Delete(new(M), "id = ?", id)
	if res.Error != nil {
		return mapErr(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, gorm.ErrRecordNotFound):
		return ErrNotFound
	case errors.Is(err, gorm.ErrDuplicatedKey):
		return errors.Join(ErrConflict, err)
	case errors.Is(err, gorm.ErrForeignKeyViolated):
		return errors.Join(ErrInvalidReference, err)
	default:
		return err
	}
}
