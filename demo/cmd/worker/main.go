package main

import (
	"log"

	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"demo/internal/workflows"
)

func main() {
	c, err := client.Dial(client.Options{}) // localhost:7233 par défaut
	if err != nil {
		log.Fatalf("temporal client: %v", err)
	}
	defer c.Close()

	w := worker.New(c, workflows.TaskQueue, worker.Options{})
	w.RegisterWorkflow(workflows.OrchestratorWorkflow)
	w.RegisterWorkflow(workflows.WorkflowA)
	w.RegisterWorkflow(workflows.WorkflowB)
	w.RegisterWorkflow(workflows.WorkflowC)

	log.Printf("worker listening on task queue %q", workflows.TaskQueue)
	// Bloque jusqu'à SIGINT/SIGTERM puis arrête proprement.
	if err := w.Run(worker.InterruptCh()); err != nil {
		log.Fatalf("worker: %v", err)
	}
}
