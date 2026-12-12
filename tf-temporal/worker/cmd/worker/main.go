// Commande worker : écoute la task queue Temporal et exécute terraform.
package main

import (
	"log/slog"
	"os"
	"path/filepath"

	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/example/terraform-worker/internal/activities"
	"github.com/example/terraform-worker/internal/terraform"
	"github.com/example/terraform-worker/internal/workflows"
)

func getenv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	var (
		hostPort    = getenv("TEMPORAL_ADDRESS", client.DefaultHostPort)
		namespace   = getenv("TEMPORAL_NAMESPACE", client.DefaultNamespace)
		taskQueue   = getenv("TASK_QUEUE", "terraform-task-queue")
		tfBinary    = getenv("TF_BINARY", "terraform")
		templateDir = getenv("TF_TEMPLATE_DIR", "./terraform")
		workDir     = getenv("TF_WORK_DIR", filepath.Join(os.TempDir(), "terraform-runs"))
	)

	if err := os.MkdirAll(workDir, 0o750); err != nil {
		logger.Error("cannot create work dir", "dir", workDir, "error", err)
		os.Exit(1)
	}

	c, err := client.Dial(client.Options{
		HostPort:  hostPort,
		Namespace: namespace,
		Logger:    tlog.NewStructuredLogger(logger),
	})
	if err != nil {
		logger.Error("unable to connect to temporal", "error", err)
		os.Exit(1)
	}
	defer c.Close()

	runner := terraform.NewRunner(terraform.ExecExecutor{Binary: tfBinary, Env: terraform.DefaultEnv})

	w := worker.New(c, taskQueue, worker.Options{})
	w.RegisterWorkflowWithOptions(workflows.TerraformWorkflow, workflow.RegisterOptions{Name: workflows.Name})
	w.RegisterActivity(&activities.Activities{
		Runner:      runner,
		TemplateDir: templateDir,
		WorkDir:     workDir,
	})

	logger.Info("worker starting", "task_queue", taskQueue, "template_dir", templateDir, "work_dir", workDir)
	if err := w.Run(worker.InterruptCh()); err != nil {
		logger.Error("worker stopped", "error", err)
		os.Exit(1)
	}
}
