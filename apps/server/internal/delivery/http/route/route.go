package route

import (
	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/delivery/http"
)

// RouteConfig lists every controller and guard. Feature tasks append fields and
// register their routes in Setup. Guards are applied per route, so unknown
// paths stay 404 instead of turning into 401.
type RouteConfig struct {
	App                          *fiber.App
	AuthController               *http.AuthController
	UserAdminController          *http.UserAdminController
	CustomerSessionController    *http.CustomerSessionController
	OperationalSessionController *http.OperationalSessionController

	StaffAuth    fiber.Handler // bearer token; sets the actor
	AdminOnly    fiber.Handler // after StaffAuth: 403 unless admin
	CustomerAuth fiber.Handler // customer cookie + CSRF on mutations
}

func (c *RouteConfig) Setup() {
	c.SetupGuestRoute()
	c.SetupStaffRoute()
	c.SetupAdminRoute()
	c.SetupCustomerRoute()
}

func (c *RouteConfig) SetupGuestRoute() {
	c.App.Post("/api/v1/staff/auth/login", c.AuthController.Login)
	c.App.Post("/api/v1/customer/sessions", c.CustomerSessionController.Create)
}

func (c *RouteConfig) SetupStaffRoute() {
	c.App.Post("/api/v1/staff/auth/logout", c.StaffAuth, c.AuthController.Logout)
	c.App.Get("/api/v1/staff/me", c.StaffAuth, c.AuthController.Me)
	c.App.Get("/api/v1/staff/operational-sessions/current", c.StaffAuth, c.OperationalSessionController.Current)
	c.App.Get("/api/v1/staff/operational-sessions", c.StaffAuth, c.OperationalSessionController.History)
}

func (c *RouteConfig) SetupAdminRoute() {
	c.App.Get("/api/v1/admin/users", c.StaffAuth, c.AdminOnly, c.UserAdminController.List)
	c.App.Post("/api/v1/admin/users", c.StaffAuth, c.AdminOnly, c.UserAdminController.Create)
	c.App.Patch("/api/v1/admin/users/:user_id", c.StaffAuth, c.AdminOnly, c.UserAdminController.Update)
	c.App.Post("/api/v1/admin/users/:user_id/reset-password", c.StaffAuth, c.AdminOnly, c.UserAdminController.ResetPassword)
}

func (c *RouteConfig) SetupCustomerRoute() {
	c.App.Get("/api/v1/customer/csrf-token", c.CustomerAuth, c.CustomerSessionController.CSRFToken)
}
