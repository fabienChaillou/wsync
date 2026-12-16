// Package app assemble le worker : un worker Temporal par (namespace × task queue).
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	wf "github.com/fabienChaillou/platform/shared/workflows"
	"github.com/fabienChaillou/platform/worker/internal/activities"
	"github.com/fabienChaillou/platform/worker/internal/apiclient"
	"github.com/fabienChaillou/platform/worker/internal/config"
	"github.com/fabienChaillou/platform/worker/internal/executor"
	"github.com/fabienChaillou/platform/worker/internal/workflows"
)

// Run démarre les workers et bloque jusqu'à l'annulation de ctx.
func Run(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	api := apiclient.New(cfg.APIBaseURL, nil, cfg.APIToken)

	namespaces := cfg.Namespaces
	if len(namespaces) == 0 {
		var err error
		if namespaces, err = api.ListNamespaces(ctx); err != nil {
			return fmt.Errorf("list namespaces from api: %w", err)
		}
	}
	if len(namespaces) == 0 {
		return errors.New("no namespace to serve (create one via POST /v2/namespaces or set WORKER_NAMESPACES)")
	}

	root, err := client.Dial(client.Options{
		HostPort: cfg.TemporalHostPort, Namespace: namespaces[0], Logger: tlog.NewStructuredLogger(log),
	})
	if err != nil {
		return fmt.Errorf("temporal dial: %w", err)
	}
	defer root.Close()

	acts := &activities.Activities{API: api, Exec: executor.Echo{}}
	impls := workflows.Implementations()

	var running []worker.Worker
	defer func() {
		for _, w := range running {
			w.Stop()
		}
	}()

	for i, ns := range namespaces {
		c := root
		if i > 0 {
			if c, err = client.NewClientFromExisting(root, client.Options{Namespace: ns, Logger: tlog.NewStructuredLogger(log)}); err != nil {
				return fmt.Errorf("namespace %s: %w", ns, err)
			}
			defer c.Close()
		}

		for queue, defs := range wf.ByTaskQueue() {
			w := worker.New(c, string(queue), worker.Options{})
			for _, d := range defs {
				fn, ok := impls[d.Name]
				if !ok {
					return fmt.Errorf("workflow %s has no implementation", d.Name)
				}
				w.RegisterWorkflowWithOptions(fn, workflow.RegisterOptions{Name: string(d.Name)})
			}
			w.RegisterActivity(acts)

			if err := w.Start(); err != nil {
				return fmt.Errorf("start worker %s/%s: %w", ns, queue, err)
			}
			running = append(running, w)
			log.Info("worker started", "namespace", ns, "task_queue", queue, "workflows", len(defs))
		}
	}

	<-ctx.Done()
	log.Info("shutting down workers")
	return nil
}
