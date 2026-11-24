package config

import (
	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"gorm.io/gorm"
)

type BootstrapConfig struct {
	DB       *gorm.DB
	App      *fiber.App
	Log      *logrus.Logger
	Validate *validator.Validate
	Config   *viper.Viper
}

// Bootstrap is the single wiring point: repository -> usecase -> controller ->
// middleware -> routes. Feature tasks (T102+) append their wiring here.
func Bootstrap(c *BootstrapConfig) {
	c.App.Get("/healthz", func(ctx *fiber.Ctx) error {
		sqlDB, err := c.DB.DB()
		if err != nil || sqlDB.PingContext(ctx.UserContext()) != nil {
			return fiber.NewError(fiber.StatusServiceUnavailable, "database unavailable")
		}
		return ctx.JSON(fiber.Map{"status": "ok"})
	})
}
