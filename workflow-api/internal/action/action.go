// Package action gère le catalogue des actions disponibles. Une action associe un
// nom public au type de workflow enregistré dans l'application worker.
package action

import (
	"context"
	"time"
)

type Action struct {
	ID           string
	Name         string
	WorkflowType string
	Description  string
	CreatedAt    time.Time
}

type Repository interface {
	Create(ctx context.Context, a Action) error
	List(ctx context.Context) ([]Action, error)
}
