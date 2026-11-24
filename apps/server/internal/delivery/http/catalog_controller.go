package http

import (
	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type CatalogController struct {
	Log      *logrus.Logger
	UseCase  *usecase.CatalogUseCase
	Sessions *usecase.OperationalSessionUseCase
	Settings *usecase.SettingsUseCase
	Base     func(*fiber.Ctx) string
}

func NewCatalogController(u *usecase.CatalogUseCase, s *usecase.OperationalSessionUseCase, st *usecase.SettingsUseCase, base func(*fiber.Ctx) string, l *logrus.Logger) *CatalogController {
	return &CatalogController{Log: l, UseCase: u, Sessions: s, Settings: st, Base: base}
}

func (c *CatalogController) Catalog(ctx *fiber.Ctx) error {
	out, err := c.UseCase.List(ctx.UserContext())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *CatalogController) TableContext(ctx *fiber.Ctx) error {
	table, err := c.UseCase.TableByToken(ctx.UserContext(), ctx.Params("token"))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"table": table, "confirm_required": true})
}

// ServiceStatus is polled by every open guest page: plain reads only, no row lock.
func (c *CatalogController) ServiceStatus(ctx *fiber.Ctx) error {
	session, err := c.Sessions.Current(ctx.UserContext())
	if err != nil {
		return err
	}
	settings, err := c.Settings.Current(ctx.UserContext())
	if err != nil {
		return err
	}
	status := session.Status
	if status == "not_open" { // no shift: guests still read "closed"
		status = "closed"
	}
	return Respond(ctx, fiber.StatusOK, model.ServiceStatusResponse{
		OrderingOpen: status == "active_accepting", Status: status, TakeawayFeeRp: settings.TakeawayFeeRp,
	})
}

func (c *CatalogController) Tables(ctx *fiber.Ctx) error {
	tables, err := c.UseCase.Tables(ctx.UserContext())
	if err != nil {
		return err
	}
	base := c.Base(ctx)
	out := make([]model.TableView, len(tables))
	for i, t := range tables {
		out[i] = model.NewTableView(base, t)
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"tables": out})
}

func (c *CatalogController) AdminCategories(ctx *fiber.Ctx) error {
	out, err := c.UseCase.AdminCategories(ctx.UserContext())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"categories": out})
}

func (c *CatalogController) AdminWorkGroups(ctx *fiber.Ctx) error {
	out, err := c.UseCase.AdminWorkGroups(ctx.UserContext())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"work_groups": out})
}

func (c *CatalogController) AdminMenuItems(ctx *fiber.Ctx) error {
	out, err := c.UseCase.AdminMenuItems(ctx.UserContext())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"menu_items": out})
}

func (c *CatalogController) AdminOptionGroups(ctx *fiber.Ctx) error {
	out, err := c.UseCase.AdminOptionGroups(ctx.UserContext())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"option_groups": out})
}
