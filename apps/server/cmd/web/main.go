package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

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

	config.Bootstrap(&config.BootstrapConfig{
		DB:       db,
		App:      app,
		Log:      log,
		Validate: validate,
		Config:   viperConfig,
	})

	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
		<-stop
		if err := app.ShutdownWithTimeout(10e9); err != nil {
			log.Errorf("server shutdown failed: %v", err)
		}
	}()

	addr := fmt.Sprintf("%s:%d", viperConfig.GetString("web.bind_host"), viperConfig.GetInt("web.port"))
	if err := app.Listen(addr); err != nil {
		log.Fatalf("failed to start server: %v", err)
	}
}
