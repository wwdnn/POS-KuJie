package http

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type UserAdminController struct {
	Log     *logrus.Logger
	UseCase *usecase.UserAdminUseCase
}

func NewUserAdminController(useCase *usecase.UserAdminUseCase, logger *logrus.Logger) *UserAdminController {
	return &UserAdminController{Log: logger, UseCase: useCase}
}

func (c *UserAdminController) List(ctx *fiber.Ctx) error {
	users, err := c.UseCase.List(ctx.UserContext())
	if err != nil {
		return err
	}

	return Respond(ctx, fiber.StatusOK, map[string]any{"users": users})
}

func (c *UserAdminController) Create(ctx *fiber.Ctx) error {
	request := new(model.CreateUserRequest)
	if err := Decode(ctx, request); err != nil {
		return model.ProblemInvalidUser()
	}

	actor := middleware.GetStaff(ctx)
	request.ActorID, request.ActorRole = actor.ID, actor.Role
	user, created, err := c.UseCase.Create(ctx.UserContext(), request)
	if err != nil {
		return err
	}

	// A resend of the same request is the same answer, not a second user.
	status := fiber.StatusCreated
	if !created {
		status = fiber.StatusOK
	}

	return Respond(ctx, status, user)
}

func (c *UserAdminController) Update(ctx *fiber.Ctx) error {
	request := new(model.UpdateUserRequest)
	if err := Decode(ctx, request); err != nil {
		return model.ProblemInvalidUser()
	}

	actor := middleware.GetStaff(ctx)
	request.ID, request.ActorID, request.ActorRole, request.At = ctx.Params("user_id"), actor.ID, actor.Role, time.Now()
	user, err := c.UseCase.Update(ctx.UserContext(), request)
	if err != nil {
		return err
	}

	return Respond(ctx, fiber.StatusOK, user)
}

func (c *UserAdminController) ResetPassword(ctx *fiber.Ctx) error {
	request := new(model.ResetPasswordRequest)
	if err := Decode(ctx, request); err != nil {
		return model.ProblemInvalidUser()
	}

	actor := middleware.GetStaff(ctx)
	request.ID, request.ActorID, request.ActorRole, request.At = ctx.Params("user_id"), actor.ID, actor.Role, time.Now()
	if err := c.UseCase.ResetPassword(ctx.UserContext(), request); err != nil {
		return err
	}

	return ctx.SendStatus(fiber.StatusNoContent)
}
