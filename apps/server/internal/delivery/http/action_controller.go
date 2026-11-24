package http

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

// ActionController is POST /staff/actions: one envelope, many action types. Each feature
// registers its types (type -> handler + role gate), so adding an action never edits
// another feature's file. Unregistered types behave as before: cashier 403, admin 400.
type ActionController struct {
	Log      *logrus.Logger
	UseCase  *usecase.ActionUseCase
	Base     func(*fiber.Ctx) string // public origin for QR links
	handlers map[string]usecase.ActionHandler
}

func NewActionController(useCase *usecase.ActionUseCase, base func(*fiber.Ctx) string, logger *logrus.Logger) *ActionController {
	return &ActionController{Log: logger, UseCase: useCase, Base: base, handlers: map[string]usecase.ActionHandler{}}
}

// Register panics on a duplicate type: two features claiming one name is a wiring bug.
func (c *ActionController) Register(actionType string, h usecase.ActionHandler) {
	if _, dup := c.handlers[actionType]; dup {
		panic("action type registered twice: " + actionType)
	}
	c.handlers[actionType] = h
}

func (c *ActionController) Execute(ctx *fiber.Ctx) error {
	req := new(model.ActionRequest)
	if err := Decode(ctx, req); err != nil || req.ID == "" || req.Type == "" || len(req.Payload) == 0 {
		return model.ProblemActionFormat()
	}
	actor := middleware.GetStaff(ctx)
	h, known := c.handlers[req.Type]
	if actor.Role != "admin" && !(known && h.Cashier) {
		return model.ProblemActionAdminOnly()
	}
	if !known {
		return model.ProblemInvalidAction()
	}
	out, err := c.UseCase.Execute(ctx.UserContext(), *actor, req, h, c.Base(ctx))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, json.RawMessage(out))
}
