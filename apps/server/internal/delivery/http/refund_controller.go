package http

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

// RefundController: late payment, double payment, refund completion, allocation, listing.
type RefundController struct {
	Log     *logrus.Logger
	Refunds *usecase.RefundUseCase
}

func NewRefundController(r *usecase.RefundUseCase, log *logrus.Logger) *RefundController {
	return &RefundController{Log: log, Refunds: r}
}

func (c *RefundController) LatePayment(ctx *fiber.Ctx) error {
	req := new(model.LatePaymentRequest)
	if Decode(ctx, req) != nil {
		return model.ProblemInvalidInput("Referensi dan nominal wajib diisi.")
	}
	out, err := c.Refunds.LatePayment(ctx.UserContext(), ctx.Params("id"), *req, middleware.GetStaff(ctx).ID, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"order": out.Order, "refunds": out.Refunds})
}

func (c *RefundController) LinkDoublePayment(ctx *fiber.Ctx) error {
	req := new(model.DoublePaymentRequest)
	if Decode(ctx, req) != nil {
		return model.ProblemInvalidInput("Referensi wajib diisi.")
	}
	out, err := c.Refunds.LinkDoublePayment(ctx.UserContext(), ctx.Params("id"), *req, middleware.GetStaff(ctx).ID, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"order": out.Order, "refunds": out.Refunds})
}

func (c *RefundController) Complete(ctx *fiber.Ctx) error {
	req := new(model.CompleteRefundRequest)
	if Decode(ctx, req) != nil || req.Method == "" {
		return model.ProblemInvalidInput("Metode pengembalian wajib diisi.")
	}
	refund, err := c.Refunds.Complete(ctx.UserContext(), ctx.Params("refund_id"), *req, *middleware.GetStaff(ctx), time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, refund)
}

func (c *RefundController) Allocate(ctx *fiber.Ctx) error {
	req := new(model.AllocateRefundRequest)
	if Decode(ctx, req) != nil || req.OrderID == "" {
		return model.ProblemInvalidInput("Pesanan tujuan wajib diisi.")
	}
	out, err := c.Refunds.Allocate(ctx.UserContext(), ctx.Params("refund_id"), *req, middleware.GetStaff(ctx).ID, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *RefundController) ForOrder(ctx *fiber.Ctx) error {
	refunds, err := c.Refunds.ForOrder(ctx.UserContext(), ctx.Params("id"))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"items": refunds})
}
