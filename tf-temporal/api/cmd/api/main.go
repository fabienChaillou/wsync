// Commande api : expose l'API REST Huma devant Temporal.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humachi"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"go.temporal.io/sdk/client"
	tlog "go.temporal.io/sdk/log"

	"github.com/example/terraform-api/internal/httpapi"
	"github.com/example/terraform-api/internal/runs"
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
		addr         = getenv("API_ADDR", ":8080")
		hostPort     = getenv("TEMPORAL_ADDRESS", client.DefaultHostPort)
		namespace    = getenv("TEMPORAL_NAMESPACE", client.DefaultNamespace)
		taskQueue    = getenv("TASK_QUEUE", "terraform-task-queue")
		workflowName = getenv("WORKFLOW_NAME", "TerraformWorkflow")
	)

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

	router := chi.NewMux()
	router.Use(middleware.RequestID, middleware.RealIP, middleware.Recoverer)
	router.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })

	api := humachi.New(router, huma.DefaultConfig("Terraform Runner API", "1.0.0"))
	httpapi.Register(api, runs.NewService(c, runs.Config{
		TaskQueue:    taskQueue,
		WorkflowName: workflowName,
	}), logger)

	srv := &http.Server{Addr: addr, Handler: router, ReadHeaderTimeout: 5 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		logger.Info("api listening", "addr", addr, "docs", "http://localhost"+addr+"/docs")
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http server error", "error", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
	}
}
