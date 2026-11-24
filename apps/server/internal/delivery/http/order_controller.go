package http

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

// OrderController serves the guest's order endpoints and the staff order reads.
type OrderController struct {
	Log   *logrus.Logger
	Order *usecase.OrderUseCase
	Query *usecase.OrderQueryUseCase
}

func NewOrderController(order *usecase.OrderUseCase, query *usecase.OrderQueryUseCase, logger *logrus.Logger) *OrderController {
	return &OrderController{Log: logger, Order: order, Query: query}
}

// Create: the Idempotency-Key header is the submission identity (a body order_id
// must agree). 201 for a new order, 200 for a replay.
func (c *OrderController) Create(ctx *fiber.Ctx) error {
	request := new(model.CreateOrderRequest)
	if err := Decode(ctx, request); err != nil {
		return model.ProblemOrderFormat()
	}
	request.IdempotencyKey = ctx.Get("Idempotency-Key")
	request.CustomerSessionID = middleware.GetCustomerSession(ctx).ID
	request.Now = time.Now().UTC()
	result, err := c.Order.Create(ctx.UserContext(), request)
	if err != nil {
		return err
	}
	status := fiber.StatusCreated
	if result.Replayed {
		status = fiber.StatusOK
	}
	return Respond(ctx, status, result.Order)
}

func (c *OrderController) List(ctx *fiber.Ctx) error {
	limit, after, err := PageParams(ctx)
	if err != nil {
		return err
	}
	rows, next, err := c.Query.CustomerOrders(ctx.UserContext(), middleware.GetCustomerSession(ctx).ID, after, limit)
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, pageBody(rows, next))
}

func (c *OrderController) Get(ctx *fiber.Ctx) error {
	view, err := c.Query.CustomerOrder(ctx.UserContext(), ctx.Params("id"), middleware.GetCustomerSession(ctx).ID, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, view)
}

func (c *OrderController) Receipt(ctx *fiber.Ctx) error {
	receipt, err := c.Query.Receipt(ctx.UserContext(), ctx.Params("id"), middleware.GetCustomerSession(ctx).ID, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, receipt)
}

// Submission: not_found answers 404 with a body, so the client knows resending is safe.
func (c *OrderController) Submission(ctx *fiber.Ctx) error {
	out, err := c.Query.Submission(ctx.UserContext(), ctx.Params("id"), middleware.GetCustomerSession(ctx).ID, time.Now().UTC())
	if err != nil {
		return err
	}
	if out.State == "not_found" {
		return Respond(ctx, fiber.StatusNotFound, out)
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *OrderController) StaffList(ctx *fiber.Ctx) error {
	out, err := c.Query.StaffOrders(ctx.UserContext(), ctx.Query("status"))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *OrderController) StaffByCode(ctx *fiber.Ctx) error {
	out, err := c.Query.StaffOrderByCode(ctx.UserContext(), ctx.Params("code"))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *OrderController) PaperNumber(ctx *fiber.Ctx) error {
	out, err := c.Query.PaperNumber(ctx.UserContext(), ctx.Params("code"))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *OrderController) Progress(ctx *fiber.Ctx) error {
	out, err := c.Query.Progress(ctx.UserContext(), ctx.Params("id"))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, out)
}

// Transactions is the Riwayat list; both roles read it.
func (c *OrderController) Transactions(ctx *fiber.Ctx) error {
	limit, after, err := PageParams(ctx)
	if err != nil {
		return err
	}
	filter := model.TransactionFilter{Search: strings.TrimSpace(ctx.Query("q")), RefundPending: ctx.Query("refund") == "pending"}
	rows, next, err := c.Query.Transactions(ctx.UserContext(), filter, after, limit)
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, pageBody(rows, next))
}

func pageBody(items any, next *model.Cursor) map[string]any {
	out := map[string]any{"items": items, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = SignCursor(*next)
	}
	return out
}
