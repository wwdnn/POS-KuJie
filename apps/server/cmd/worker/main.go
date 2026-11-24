package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/thekujie/server/internal/config"
)

func main() {
	viperConfig := config.NewViper()
	log := config.NewLogger(viperConfig)
	db := config.NewDatabase(viperConfig, log)
	// The web process owns migrations; the worker only reads and writes outbox rows.
	worker := config.NewOutboxWorker(db, log, config.NewValidator(viperConfig), viperConfig)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Infof("worker starting: id=%s concurrency=%d", worker.ID, worker.Concurrency)
	worker.Run(ctx)
	log.Info("worker stopped")
}
