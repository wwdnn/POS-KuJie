// Package middleware holds the reusable auth guards.
package middleware

import (
	"strings"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

const staffKey = "staff"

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

func NewAdminOnly() fiber.Handler {
	return RequireRole("Hanya admin dapat mengelola pengguna.", "admin")
}

func GetStaff(ctx *fiber.Ctx) *model.Auth { return ctx.Locals(staffKey).(*model.Auth) }

func GetStaffToken(ctx *fiber.Ctx) string { return ctx.Locals(tokenKey).(string) }
