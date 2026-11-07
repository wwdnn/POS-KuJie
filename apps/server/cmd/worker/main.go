package main

import (
	"context"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/thekujie/server/internal/ops"
	"github.com/thekujie/server/internal/postgres"
	"github.com/thekujie/server/internal/telemetry"
)

func main() {
	logger := telemetry.NewLogger()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		logger.Error("DATABASE_URL is required")
		os.Exit(1)
	}
	pool, err := postgres.Open(context.Background(), url)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	// The server owns migrations; the worker only reads and writes outbox rows.
	host, _ := os.Hostname()
	concurrency, _ := strconv.Atoi(os.Getenv("WORKER_CONCURRENCY"))
	if concurrency < 1 {
		concurrency = 4
	}
	worker := &ops.Worker{
		Outbox:       postgres.NewServices(pool, nil).Outbox,
		Integrations: ops.NewIntegrations(os.Getenv("SHEETS_WEBHOOK_URL"), os.Getenv("TELEGRAM_BOT_URL"), os.Getenv("TELEGRAM_CHAT_ID")),
		Logger:       logger,
		ID:           host + "-" + strconv.Itoa(os.Getpid()),
		Concurrency:  concurrency,
		Lease:        2 * time.Minute,
		Interval:     2 * time.Second,
		Now:          time.Now,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Info("worker starting", "id", worker.ID, "concurrency", concurrency)
	worker.Run(ctx)
	logger.Info("worker stopped")
}
