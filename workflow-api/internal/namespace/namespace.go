// Package namespace gère les namespaces Temporal connus de l'API, un par équipe.
// Simple CRUD : pas de couche service, le handler utilise directement Repository.
package namespace

import (
	"context"
	"time"
)

// Pattern est le format d'un nom. Il sert aussi dans les chemins Vault.
const Pattern = `^[a-z0-9][a-z0-9-]{1,62}$`

type Namespace struct {
	ID        string
	Name      string
	TaskQueue string
	CreatedAt time.Time
}

type Repository interface {
	Create(ctx context.Context, n Namespace) error
	List(ctx context.Context) ([]Namespace, error)
}
