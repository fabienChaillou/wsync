package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/fabienChaillou/platform/worker/internal/app"
	"github.com/fabienChaillou/platform/worker/internal/config"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := app.Run(ctx, config.Load(), log); err != nil {
		log.Error("worker stopped", "err", err)
		os.Exit(1)
	}
}
