// Package app assemble l'application. C'est le seul package qui connaît toutes
// les dépendances concrètes.
package app

import (
	"context"
	"log/slog"
	"os"

	"github.com/danielgtaylor/huma/v2/humacli"
	"github.com/spf13/cobra"

	"github.com/example/workflow-api/internal/platform/config"
)

// Options est rempli par la ligne de commande ou par les variables SERVICE_CONFIG
// et SERVICE_PORT. Le reste est dans le fichier YAML.
type Options struct {
	Config string `doc:"Fichier de configuration YAML" short:"c" default:"config.yaml"`
	Port   int    `doc:"Port d'écoute, remplace server.port" short:"p"`
}

func (o *Options) load() (config.Config, error) {
	cfg, err := config.Load(o.Config)
	if o.Port != 0 {
		cfg.Server.Port = o.Port
	}
	return cfg, err
}

// App relie le cycle de vie de humacli à serve.
type App struct {
	opts   *Options
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// New n'ouvre aucune connexion : humacli l'appelle aussi avant les
// sous-commandes comme migrate.
func New(opts *Options) *App {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	return &App{opts: opts, ctx: ctx, cancel: cancel, done: make(chan struct{})}
}

// Start sert les requêtes et bloque jusqu'à Stop.
func (a *App) Start() {
	defer close(a.done)
	exitOn(serve(a.ctx, a.opts))
}

// Stop demande l'arrêt et attend la fin des requêtes en cours.
func (a *App) Stop() {
	a.cancel()
	<-a.done
}

// MigrateCommand crée ou complète les tables.
func MigrateCommand() *cobra.Command {
	return &cobra.Command{
		Use: "migrate", Short: "Crée ou complète les tables", Args: cobra.NoArgs,
		Run: humacli.WithOptions(func(_ *cobra.Command, _ []string, opts *Options) {
			exitOn(migrate(context.Background(), opts))
		}),
	}
}

func exitOn(err error) {
	if err != nil {
		slog.Error("arrêt", "err", err)
		os.Exit(1)
	}
}
