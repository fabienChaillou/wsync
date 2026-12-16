// Worker unique : même binaire pour toutes les équipes.
// La task queue se choisit par variable d'environnement :
//
//	TASK_QUEUE=default go run ./cmd/worker
//	TASK_QUEUE=heavy   go run ./cmd/worker
package main

import (
	"log"
	"os"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"example.com/temporal-teams-demo/internal/activities"
	"example.com/temporal-teams-demo/internal/shared"
	"example.com/temporal-teams-demo/internal/workflows"
)

func main() {
	queue := getenv("TASK_QUEUE", shared.DefaultTaskQueue)

	c, err := client.Dial(client.Options{
		HostPort:  getenv("TEMPORAL_ADDRESS", "localhost:7233"),
		Namespace: shared.Namespace,
	})
	if err != nil {
		log.Fatalln("temporal dial:", err)
	}
	defer c.Close()

	w := worker.New(c, queue, worker.Options{})
	w.RegisterWorkflowWithOptions(workflows.DeployWorkflow, workflow.RegisterOptions{Name: shared.WorkflowDeploy})
	w.RegisterActivity(&activities.Activities{})

	log.Printf("worker started: namespace=%s queue=%s", shared.Namespace, queue)
	if err := w.Run(worker.InterruptCh()); err != nil {
		log.Fatalln("worker:", err)
	}
}

func getenv(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
