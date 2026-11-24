package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/thekujie/server/internal/config"
)

func main() {
	viperConfig := config.NewViper()
	log := config.NewLogger(viperConfig)
	db := config.NewDatabase(viperConfig, log)
	if err := config.Migrate(db); err != nil {
		log.Fatalf("database migration failed: %v", err)
	}
	validate := config.NewValidator(viperConfig)
	app := config.NewFiber(viperConfig)

	stopMetrics := config.Metrics(app, viperConfig.GetInt("metrics.port"), log)
	defer stopMetrics()

	config.Bootstrap(&config.BootstrapConfig{
		DB:       db,
		App:      app,
		Log:      log,
		Validate: validate,
		Config:   viperConfig,
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Detached and abandoned photos are removed hourly; retention is days, so a missed tick is harmless.
	go func() {
		for tick := time.NewTicker(time.Hour); ; {
			if n, err := config.MediaUseCase.Collect(ctx, time.Now()); err != nil {
				log.Warnf("media collection failed: %v", err)
			} else if n > 0 {
				log.Infof("media collected: removed %d", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		<-stop
		cancel()
		if err := app.ShutdownWithTimeout(10e9); err != nil {
			log.Errorf("server shutdown failed: %v", err)
		}
	}()

	addr := fmt.Sprintf("%s:%d", viperConfig.GetString("web.bind_host"), viperConfig.GetInt("web.port"))
	if err := app.Listen(addr); err != nil {
		log.Fatalf("failed to start server: %v", err)
	}
}
