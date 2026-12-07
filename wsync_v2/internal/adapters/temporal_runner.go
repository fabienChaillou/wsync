package adapters

import (
	"context"

	"go.temporal.io/sdk/client"
)

// TemporalRunner démarre un workflow par son NOM (pas besoin d'importer le code du worker)
// et attend son résultat : c'est ce qui rend l'enchaînement séquentiel.
type TemporalRunner struct {
	Client    client.Client
	TaskQueue string
}

func (r *TemporalRunner) Run(ctx context.Context, workflowID, workflow string, input any) error {
	run, err := r.Client.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
		ID:        workflowID,
		TaskQueue: r.TaskQueue,
	}, workflow, input)
	if err != nil {
		return err
	}
	return run.Get(ctx, nil)
}
