package config

import (
	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"github.com/thekujie/server/internal/delivery/http"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/delivery/http/route"
	"github.com/thekujie/server/internal/repository"
	"github.com/thekujie/server/internal/usecase"
	"gorm.io/gorm"
)

// Build is the release version, set at link time with
// -X github.com/thekujie/server/internal/config.Build=...; deploy smoke tests compare it.
var Build = "dev"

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
	c.App.Get("/version", func(ctx *fiber.Ctx) error {
		return ctx.JSON(fiber.Map{"api": "v1", "build": Build})
	})

	// repositories
	authRepository := repository.NewAuthRepository()
	userAdminRepository := repository.NewUserAdminRepository()
	customerSessionRepository := repository.NewCustomerSessionRepository()
	operationalSessionRepository := repository.NewOperationalSessionRepository()

	// use cases
	authUseCase := usecase.NewAuthUseCase(c.DB, c.Log, c.Validate, authRepository)
	userAdminUseCase := usecase.NewUserAdminUseCase(c.DB, c.Log, c.Validate, userAdminRepository, authRepository)
	customerSessionUseCase := usecase.NewCustomerSessionUseCase(c.DB, c.Log, c.Validate, customerSessionRepository)
	operationalSessionUseCase := usecase.NewOperationalSessionUseCase(c.DB, c.Log, c.Validate, operationalSessionRepository)

	// controllers
	authController := http.NewAuthController(authUseCase, c.Log)
	userAdminController := http.NewUserAdminController(userAdminUseCase, c.Log)
	customerSessionController := http.NewCustomerSessionController(customerSessionUseCase, c.Log)
	operationalSessionController := http.NewOperationalSessionController(operationalSessionUseCase, c.Log)

	routeConfig := route.RouteConfig{
		App:                          c.App,
		AuthController:               authController,
		UserAdminController:          userAdminController,
		CustomerSessionController:    customerSessionController,
		OperationalSessionController: operationalSessionController,
		StaffAuth:                    middleware.NewStaffAuth(authUseCase, c.Log),
		AdminOnly:                    middleware.NewAdminOnly(),
		CustomerAuth:                 middleware.NewCustomerAuth(customerSessionUseCase),
	}
	routeConfig.Setup()
}
