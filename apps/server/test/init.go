// Package test holds the black-box HTTP tests that drive the real Fiber app over PostgreSQL.
package test

import (
	"os"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"github.com/thekujie/server/internal/config"
	"gorm.io/gorm"
)

var (
	viperConfig *viper.Viper
	db          *gorm.DB
	log         *logrus.Logger
)

func init() {
	if os.Getenv("DATABASE_URL") == "" {
		return
	}
	viperConfig = config.NewViper()
	log = config.NewLogger(viperConfig)
	viperConfig.Set("media.dir", os.TempDir()+"/thekujie-test-media")
	db = config.NewDatabase(viperConfig, log)
	if err := config.Migrate(db); err != nil {
		log.Fatalf("migration failed: %v", err)
	}
}

func buildApp() *fiber.App {
	validate := config.NewValidator(viperConfig)
	app := config.NewFiber(viperConfig)
	config.Bootstrap(&config.BootstrapConfig{DB: db, App: app, Log: log, Validate: validate, Config: viperConfig})

	return app
}
