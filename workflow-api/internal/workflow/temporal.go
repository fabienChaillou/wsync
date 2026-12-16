package workflow

import (
	"context"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"

	"github.com/example/workflow-api/contracts"
)

const startTimeout = 5 * time.Second

// Clients fournit le client Temporal d'un namespace.
type Clients interface {
	For(ctx context.Context, namespace string) (client.Client, error)
}

// TemporalStarter implémente Starter.
type TemporalStarter struct{ clients Clients }

func NewTemporalStarter(c Clients) *TemporalStarter { return &TemporalStarter{clients: c} }

var _ Starter = (*TemporalStarter)(nil)

// Start désigne le workflow par son nom : son code est dans une autre application.
//
// L'identifiant est déterministe. Si le workflow existe déjà, le SDK renvoie
// l'exécution existante sans erreur et rien n'est lancé une seconde fois.
func (t *TemporalStarter) Start(ctx context.Context, w Workflow, in contracts.StartInput) error {
	ctx, cancel := context.WithTimeout(ctx, startTimeout)
	defer cancel()
	c, err := t.clients.For(ctx, w.Namespace.Name)
	if err != nil {
		return err
	}
	_, err = c.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:                    w.Action.Name + "/" + w.ID,
		TaskQueue:             w.Namespace.TaskQueue,
		WorkflowIDReusePolicy: enumspb.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
	}, w.Action.WorkflowType, in)
	return err
}
