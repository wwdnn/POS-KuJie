package http

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type CustomerSessionController struct {
	Log     *logrus.Logger
	UseCase *usecase.CustomerSessionUseCase
}

func NewCustomerSessionController(useCase *usecase.CustomerSessionUseCase, logger *logrus.Logger) *CustomerSessionController {
	return &CustomerSessionController{Log: logger, UseCase: useCase}
}

func (c *CustomerSessionController) Create(ctx *fiber.Ctx) error {
	request := new(model.CreateCustomerSessionRequest)
	if err := Decode(ctx, request); err != nil {
		return model.ProblemInvalidInput("Isi permintaan tidak sah.")
	}

	request.At = time.Now().UTC()
	session, err := c.UseCase.Create(ctx.UserContext(), request)
	if err != nil {
		return err
	}

	// Cookie holds the raw token; only its fingerprint is stored.
	ctx.Cookie(&fiber.Cookie{
		Name: middleware.CustomerCookie, Value: session.Token, Path: "/api/v1/customer",
		HTTPOnly: true,
		Secure:   ctx.Secure() || ctx.Get("X-Forwarded-Proto") == "https", SameSite: fiber.CookieSameSiteLaxMode,
		MaxAge: int(usecase.CustomerSessionDuration / time.Second),
	})

	return Respond(ctx, fiber.StatusOK, map[string]any{"session_id": session.ID, "csrf_token": session.CSRFToken})
}

func (c *CustomerSessionController) CSRFToken(ctx *fiber.Ctx) error {
	s := middleware.GetCustomerSession(ctx)
	return Respond(ctx, fiber.StatusOK, map[string]any{"csrf_token": s.CSRFToken, "session_id": s.ID, "table_id": s.TableID})
}
