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

	"github.com/fabienChaillou/platform/api/internal/config"
	"github.com/fabienChaillou/platform/api/internal/database"
	"github.com/fabienChaillou/platform/api/internal/httpapi"
	"github.com/fabienChaillou/platform/api/internal/legacy"
	"github.com/fabienChaillou/platform/api/internal/model"
	"github.com/fabienChaillou/platform/api/internal/repository"
	"github.com/fabienChaillou/platform/api/internal/server"
	"github.com/fabienChaillou/platform/api/internal/service"
	"github.com/fabienChaillou/platform/api/pkg/temporal"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(log)
	if err := run(log); err != nil {
		log.Error("api stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	cfg := config.Load()

	// --- DB ---
	db, err := database.Open(cfg.DatabaseDSN)
	if err != nil {
		return err
	}
	if cfg.AutoMigrate {
		if err := database.Migrate(db); err != nil {
			return err
		}
	}

	// --- Temporal ---
	registry, err := temporal.NewRegistry(temporal.Options{
		HostPort: cfg.TemporalHostPort, DefaultNamespace: cfg.TemporalDefaultNS, Logger: log,
	})
	if err != nil {
		return err
	}
	defer registry.Close()
	gateway := temporal.NewGateway(registry)

	// --- Stores ---
	nsBase := repository.NewGorm[model.Namespace](db)
	nsSync := service.NewNamespaceSync(nsBase, registry, log)
	if err := nsSync.Run(ctx); err != nil {
		log.Warn("initial namespace sync incomplete", "err", err)
	}
	go nsSync.Loop(ctx, cfg.NamespaceSyncInterval)

	namespaces := service.NewSyncingNamespaceStore(nsBase, nsSync)
	workspaces := repository.NewGorm[model.Workspace](db)
	variables := repository.NewGorm[model.Variable](db)
	actions := repository.NewGorm[model.Action](db)

	// --- Legacy (migration v2) ---
	var legacyHandler http.Handler
	if cfg.LegacyUpstreamURL != "" {
		proxy, err := legacy.Proxy(cfg.LegacyUpstreamURL)
		if err != nil {
			return err
		}
		sunset, _ := time.Parse(time.RFC3339, cfg.LegacySunset)
		legacyHandler = legacy.Deprecated(proxy, sunset, "/docs")
	}

	handler := server.New(httpapi.Deps{
		Namespaces: namespaces,
		Workspaces: workspaces,
		Variables:  variables,
		Actions:    actions,
		Runner:     service.NewActionService(workspaces, nsBase, actions, gateway),
		Workflows:  gateway,
	}, legacyHandler)

	srv := &http.Server{Addr: cfg.HTTPAddr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	errCh := make(chan error, 1)
	go func() {
		log.Info("api listening", "addr", cfg.HTTPAddr, "docs", "/docs")
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
