package http

import (
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

// PaymentController: POST customer/orders/:id/payment-claims and staff/orders/:id/verify-qris.
type PaymentController struct {
	Log     *logrus.Logger
	Payment *usecase.PaymentUseCase
}

func NewPaymentController(p *usecase.PaymentUseCase, log *logrus.Logger) *PaymentController {
	return &PaymentController{Log: log, Payment: p}
}

func (c *PaymentController) Claim(ctx *fiber.Ctx) error {
	order, err := c.Payment.ClaimPaid(ctx.UserContext(), ctx.Params("id"), middleware.GetCustomerSession(ctx).ID, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, order)
}

func (c *PaymentController) VerifyQRIS(ctx *fiber.Ctx) error {
	req := new(model.VerifyQRISRequest)
	if err := Decode(ctx, req); err != nil {
		return model.ProblemVerifyInput()
	}
	res, err := c.Payment.VerifyQRIS(ctx.UserContext(), ctx.Params("id"), req, middleware.GetStaff(ctx).ID, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, res)
}
