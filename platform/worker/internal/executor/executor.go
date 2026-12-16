// Package executor contient ce qui exécute réellement une action
// (Terraform CLI, script, ...). Ici une implémentation factice à remplacer.
package executor

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/fabienChaillou/platform/shared/contracts"
)

// Request décrit une exécution.
type Request struct {
	WorkspaceID string
	Type        contracts.ActionType
	Variables   map[string]string
}

// Executor est le port d'exécution.
type Executor interface {
	Run(ctx context.Context, req Request) (output string, err error)
}

// Echo est un exécuteur de démonstration : il n'exécute rien.
type Echo struct{}

func (Echo) Run(ctx context.Context, req Request) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	keys := make([]string, 0, len(req.Variables))
	for k := range req.Variables {
		keys = append(keys, k) // jamais les valeurs : elles iraient dans l'historique Temporal
	}
	sort.Strings(keys)
	return fmt.Sprintf("%s on workspace %s with variables [%s]", req.Type, req.WorkspaceID, strings.Join(keys, ", ")), nil
}
