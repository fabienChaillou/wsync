package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/example/workflow-api/internal/action"
	"github.com/example/workflow-api/internal/namespace"
	"github.com/example/workflow-api/internal/platform/auth"
	"github.com/example/workflow-api/internal/platform/config"
	"github.com/example/workflow-api/internal/platform/database"
	"github.com/example/workflow-api/internal/platform/httpx"
	"github.com/example/workflow-api/internal/platform/temporal"
	"github.com/example/workflow-api/internal/platform/vault"
	"github.com/example/workflow-api/internal/variable"
	"github.com/example/workflow-api/internal/workflow"
)

// services regroupe ce que les routes utilisent.
type services struct {
	namespaces namespace.Repository
	actions    action.Repository
	variables  *variable.Service
	workflows  *workflow.Service
}

// newAPI assemble les middlewares et les routes. Les tests l'appellent avec de
// fausses dépendances.
func newAPI(tokens auth.Tokens, s services) http.Handler {
	cfg := huma.DefaultConfig("Workflow API", "2.0.0")
	auth.Configure(&cfg)

	mux := http.NewServeMux()
	api := humago.New(mux, cfg)
	api.UseMiddleware(auth.Middleware(api, tokens)) // avant toute route

	huma.Register(api, huma.Operation{
		OperationID: "health", Method: http.MethodGet, Path: "/healthz", Security: auth.Public,
	}, func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })

	v2 := huma.NewGroup(api, "/v2")
	namespace.Register(v2, s.namespaces)
	action.Register(v2, s.actions)
	variable.Register(v2, s.variables)
	workflow.Register(v2, s.workflows)

	return httpx.Chain(mux, httpx.RequestID, httpx.AccessLog, httpx.Recover)
}

// serve connecte tout, puis sert les requêtes jusqu'à l'annulation de ctx.
func serve(ctx context.Context, opts *Options) error {
	cfg, err := opts.load()
	if err != nil {
		return err
	}
	secrets, db, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeDB(db)

	byCaller, err := secrets.Read(ctx, cfg.Vault.TokensSecret)
	if err != nil {
		return err
	}
	tokens, err := auth.NewTokens(byCaller)
	if err != nil {
		return err
	}
	clients := temporal.NewClients(cfg.Temporal.Address)
	defer clients.Close()

	namespaces, actions, variables := namespace.NewStore(db), action.NewStore(db), variable.NewStore(db)
	workflows := workflow.NewService(workflow.Deps{
		Workflows:  workflow.NewStore(db),
		Namespaces: namespaces,
		Actions:    actions,
		Variables:  variables,
		Starter:    workflow.NewTemporalStarter(clients),
		NewID:      uuid.NewString,
		Now:        time.Now,
	})
	handler := newAPI(tokens, services{
		namespaces: namespaces,
		actions:    actions,
		variables:  variable.NewService(variables, namespaces, secrets),
		workflows:  workflows,
	})

	var background sync.WaitGroup
	defer background.Wait()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	background.Go(func() { relaunchLoop(ctx, workflows, cfg.Relaunch.Interval) })

	return listen(ctx, cfg.Server, handler)
}

func listen(ctx context.Context, cfg config.Server, h http.Handler) error {
	srv := &http.Server{
		Addr:              net.JoinHostPort("", strconv.Itoa(cfg.Port)),
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("API démarrée", "addr", srv.Addr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdown)
}

func relaunchLoop(ctx context.Context, svc *workflow.Service, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := svc.Relaunch(ctx, every); err != nil && !errors.Is(err, context.Canceled) {
				slog.Warn("reprise des workflows en attente", "err", err)
			}
		}
	}
}

func migrate(ctx context.Context, opts *Options) error {
	cfg, err := opts.load()
	if err != nil {
		return err
	}
	_, db, err := connect(ctx, cfg)
	if err != nil {
		return err
	}
	defer closeDB(db)
	return autoMigrate(ctx, db)
}

func autoMigrate(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).AutoMigrate(&namespace.Model{}, &action.Model{}, &variable.Model{}, &workflow.Model{})
}

// connect ouvre Vault, y lit le mot de passe, puis ouvre la base.
func connect(ctx context.Context, cfg config.Config) (*vault.Client, *gorm.DB, error) {
	secrets, err := vault.New(vault.Config{
		Address: cfg.Vault.Address, Mount: cfg.Vault.Mount,
		RoleID: cfg.Vault.RoleID, SecretID: os.Getenv("VAULT_SECRET_ID"),
	})
	if err != nil {
		return nil, nil, err
	}
	creds, err := secrets.Read(ctx, cfg.Vault.DatabaseSecret)
	if err != nil {
		return nil, nil, err
	}
	if creds["password"] == "" {
		return nil, nil, fmt.Errorf("vault: %s: clé password absente", cfg.Vault.DatabaseSecret)
	}
	db, err := database.Open(ctx, cfg.Database.DSN(creds["password"]))
	return secrets, db, err
}

func closeDB(db *gorm.DB) {
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
