// Package middleware holds the reusable guards. Later features mount them per
// route:
//
//	app.Get(path, staffAuth, controller.X)              // any signed-in staff
//	app.Post(path, staffAuth, adminOnly, controller.Y)  // admin only
//	app.Post(path, customerAuth, controller.Z)          // customer cookie + CSRF
package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

const staffKey = "staff"

// NewStaffAuth checks the bearer token (idle timeout, absolute timeout and
// revocation live in AuthUseCase.Authenticate) and stores the actor in Locals.
// Every failure is 401, as before.
func NewStaffAuth(authUseCase *usecase.AuthUseCase, log *logrus.Logger) fiber.Handler {
	return func(ctx *fiber.Ctx) error {
		header := ctx.Get(fiber.HeaderAuthorization)
		if !strings.HasPrefix(header, "Bearer ") {
			return model.ProblemUnauthorized("Token tidak tersedia.")
		}
		token := strings.TrimPrefix(header, "Bearer ")
		auth, err := authUseCase.Authenticate(ctx.UserContext(), token)
		if err != nil {
			log.WithError(err).Debug("staff authentication failed")
			return model.ProblemUnauthorized("Token tidak valid.")
		}
		ctx.Locals(staffKey, auth)
		ctx.Locals(tokenKey, token)
		return ctx.Next()
	}
}

const tokenKey = "staff_token"

// RequireRole must run after NewStaffAuth. detail is the 403 message.
func RequireRole(detail string, roles ...string) fiber.Handler {
	return func(ctx *fiber.Ctx) error {
		actor := GetStaff(ctx)
		for _, role := range roles {
			if actor.Role == role {
				return ctx.Next()
			}
		}
		return model.ProblemForbidden(detail)
	}
}

// NewAdminOnly is RequireRole("admin") with the message the user routes use.
func NewAdminOnly() fiber.Handler {
	return RequireRole("Hanya admin dapat mengelola pengguna.", "admin")
}

// GetStaff returns the authenticated actor (only valid after NewStaffAuth).
func GetStaff(ctx *fiber.Ctx) *model.Auth { return ctx.Locals(staffKey).(*model.Auth) }

// GetStaffToken returns the raw bearer token of the current request.
func GetStaffToken(ctx *fiber.Ctx) string { return ctx.Locals(tokenKey).(string) }
