// Package test holds the black-box tests: every test drives the real Fiber app
// (built by config.Bootstrap) over a real PostgreSQL, through HTTP only.
//
// Shared helpers (helper_test.go), for T103-T107 tests:
//
//	newApp(t)                  fresh app (fresh in-memory rate limiter), DB migrated,
//	                           all data tables truncated, admin + cashier + 2 cash accounts seeded
//	do(t, app, method, path, token, body)   JSON request; token "" = anonymous
//	login(t, app, username)    bearer token through the real login endpoint
//	seedUser / seedTable / count(t, sql, args...)   direct SQL for fixtures and assertions
//	testPassword               password of every seeded account
//
// Tests skip when DATABASE_URL is not set (scripts/dev-db.sh test-url prints it).
// New features add their tables to truncateSQL in helper_test.go.
package test

import (
	"os"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"github.com/thekujie/server/internal/config"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/repository"
	"github.com/thekujie/server/internal/usecase"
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
	viperConfig = config.NewViper() // finds ../config.json from apps/server/test
	log = config.NewLogger(viperConfig)
	viperConfig.Set("media.dir", os.TempDir()+"/thekujie-test-media")
	db = config.NewDatabase(viperConfig, log)
	if err := config.Migrate(db); err != nil {
		log.Fatalf("migration failed: %v", err)
	}
}

// buildApp wires a new app over the shared DB.
func buildApp() *fiber.App {
	validate := config.NewValidator(viperConfig)
	app := config.NewFiber(viperConfig)
	config.Bootstrap(&config.BootstrapConfig{DB: db, App: app, Log: log, Validate: validate, Config: viperConfig})

	// ponytail: stand-in for a real customer mutation route (orders arrive in T104),
	// so the CSRF middleware is exercised through HTTP. Delete when T104 lands.
	customerSessions := usecase.NewCustomerSessionUseCase(db, log, validate, repository.NewCustomerSessionRepository())
	guard := middleware.NewCustomerAuth(customerSessions)
	ok := func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusNoContent) }
	app.Post("/api/v1/customer/_probe", guard, ok)
	app.Get("/api/v1/customer/_probe", guard, ok)
	return app
}
