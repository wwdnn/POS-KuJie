package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/config"
	"github.com/thekujie/server/internal/httpapi"
	"github.com/thekujie/server/internal/ops"
	"github.com/thekujie/server/internal/postgres"
	"github.com/thekujie/server/internal/telemetry"
)

func main() {
	logger := telemetry.NewLogger()
	cfg, err := config.Load()
	if err != nil {
		logger.Error("configuration failed", "error", err)
		os.Exit(1)
	}

	// PostgreSQL is the only store: money, shifts and queue position have to
	// survive a restart, and no in-process copy can promise that.
	if cfg.DatabaseURL == "" {
		logger.Error("DATABASE_URL is required")
		os.Exit(1)
	}
	pool, err := postgres.Open(context.Background(), cfg.DatabaseURL)
	if err != nil {
		logger.Error("database connection failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := postgres.Migrate(context.Background(), pool); err != nil {
		logger.Error("database migration failed", "error", err)
		os.Exit(1)
	}
	services := postgres.NewServices(pool, ops.NewMediaStore(cfg.MediaDir))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tm := telemetry.New()
	tm.WatchStats(func() (telemetry.Stats, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return postgres.ReadStats(ctx, pool)
	})

	server := &http.Server{
		Addr:              cfg.BindHost + ":" + cfg.Port,
		Handler:           tm.Middleware(httpapi.NewRouterWithServices(logger, services, pool)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
	// Detached and abandoned photos are deleted after retention. Hourly is
	// plenty: retention is measured in days and the query is one indexed scan.
	go func() {
		for tick := time.NewTicker(time.Hour); ; {
			if n, err := services.Media.Collect(ctx, time.Now()); err != nil {
				logger.Warn("media collection failed", "error", err)
			} else if n > 0 {
				logger.Info("media collected", "removed", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	// Metrics stay on loopback: nothing on the public port exposes them.
	metrics := &http.Server{Addr: "127.0.0.1:" + cfg.MetricsPort, Handler: tm.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := metrics.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Warn("metrics listener stopped", "error", err)
		}
	}()
	defer metrics.Close()
	// Alerts are queued, not sent: the worker owns delivery and retry, so a
	// Telegram outage never blocks this loop. The job id carries the transition
	// time, so a restart that re-detects the same condition queues a new notice
	// only if the earlier one is gone.
	alerts := telemetry.NewAlerts(func(ctx context.Context, name string, firing bool, detail string) error {
		payload, _ := json.Marshal(map[string]any{"key": name, "detail": detail, "active": firing})
		return services.Outbox.Enqueue(ctx, application.OutboxJob{ID: fmt.Sprintf("alert:%s:%t:%d", name, firing, time.Now().Unix()), Kind: ops.KindTelegramAlert, Payload: payload})
	})
	go alerts.Run(ctx, 30*time.Second, func(c context.Context) []telemetry.Condition {
		c, cancel := context.WithTimeout(c, 3*time.Second)
		defer cancel()
		st, err := postgres.ReadStats(c, pool)
		return telemetry.Conditions(st, err == nil)
	})
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error("server shutdown failed", "error", err)
		}
	}()

	logger.Info("server starting", "address", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}
