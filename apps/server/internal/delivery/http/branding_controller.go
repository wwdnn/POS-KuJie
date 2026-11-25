package http

import (
	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

func staff(ctx *fiber.Ctx) *model.Auth { return middleware.GetStaff(ctx) }

type BrandingController struct {
	UseCase  *usecase.BrandingUseCase
	Settings *usecase.SettingsUseCase
}

func NewBrandingController(u *usecase.BrandingUseCase, s *usecase.SettingsUseCase) *BrandingController {
	return &BrandingController{UseCase: u, Settings: s}
}

func (c *BrandingController) GetQRIS(ctx *fiber.Ctx) error {
	v, err := c.UseCase.QRISView(ctx.UserContext())
	if err != nil {
		return err
	}

	return Respond(ctx, fiber.StatusOK, v)
}

func (c *BrandingController) GetReceiptTemplate(ctx *fiber.Ctx) error {
	v, err := c.UseCase.ReceiptTemplate(ctx.UserContext())
	if err != nil {
		return err
	}

	return Respond(ctx, fiber.StatusOK, v)
}

func (c *BrandingController) PutReceiptTemplate(ctx *fiber.Ctx) error {
	req := new(model.UpdateReceiptRequest)
	if err := Decode(ctx, req); err != nil {
		return model.ProblemInvalidInput("Semua field template dan expected_revision wajib.")
	}

	actor := staff(ctx)
	req.ActorID, req.ActorRole = actor.ID, actor.Role
	v, err := c.UseCase.SetReceiptTemplate(ctx.UserContext(), req)
	if err != nil {
		return err
	}

	return Respond(ctx, fiber.StatusOK, v)
}

func (c *BrandingController) GetTickets(ctx *fiber.Ctx) error {
	out, err := c.UseCase.TicketTemplates(ctx.UserContext())
	if err != nil {
		return err
	}

	return Respond(ctx, fiber.StatusOK, map[string]any{"tickets": out})
}

func (c *BrandingController) GetSettings(ctx *fiber.Ctx) error {
	s, err := c.Settings.Current(ctx.UserContext())
	if err != nil {
		return err
	}

	return Respond(ctx, fiber.StatusOK, s)
}

func (c *BrandingController) PutSettings(ctx *fiber.Ctx) error {
	var p entity.RoundingSettings
	if err := Decode(ctx, &p); err != nil {
		return model.ProblemInvalidSettings()
	}

	s, err := c.Settings.Update(ctx.UserContext(), p)
	if err != nil {
		return err
	}

	return Respond(ctx, fiber.StatusOK, s)
}
