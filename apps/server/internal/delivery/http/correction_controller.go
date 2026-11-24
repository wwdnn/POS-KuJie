package http

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

// CorrectionController: mark/cancel not-found and post-payment corrections (admin only to add).
type CorrectionController struct{ Corrections *usecase.CorrectionUseCase }

func NewCorrectionController(c *usecase.CorrectionUseCase) *CorrectionController {
	return &CorrectionController{Corrections: c}
}

func newID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *CorrectionController) MarkNotFound(ctx *fiber.Ctx) error {
	out, err := c.Corrections.MarkPaymentNotFound(ctx.UserContext(), ctx.Params("id"), time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *CorrectionController) CancelNotFound(ctx *fiber.Ctx) error {
	req := new(model.CancelNotFoundRequest)
	if Decode(ctx, req) != nil || req.Reason == "" {
		return model.ProblemInvalidInput("Alasan pembatalan wajib diisi.")
	}
	out, err := c.Corrections.Cancel(ctx.UserContext(), ctx.Params("id"), req.Reason, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *CorrectionController) Add(ctx *fiber.Ctx) error {
	req := new(model.CorrectionRequest)
	if Decode(ctx, req) != nil || req.Reason == "" || req.Kind == "" {
		return model.ProblemInvalidInput("Alasan dan jenis koreksi wajib diisi.")
	}
	out, err := c.Corrections.Add(ctx.UserContext(), usecase.CorrectionCommand{CorrectionID: newID(), RefundID: newID(), OrderID: ctx.Params("id"),
		ActorID: middleware.GetStaff(ctx).ID, Kind: req.Kind, Reason: req.Reason, AmountRp: req.AmountRp, ItemLines: req.ItemLines, At: time.Now().UTC()})
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusCreated, out)
}

func (c *CorrectionController) List(ctx *fiber.Ctx) error {
	out, err := c.Corrections.ForOrder(ctx.UserContext(), ctx.Params("id"))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"items": out})
}
