package http

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type ReserveController struct{ Reserve *usecase.ReserveUseCase }

func NewReserveController(r *usecase.ReserveUseCase) *ReserveController { return &ReserveController{r} }
func (c *ReserveController) List(ctx *fiber.Ctx) error {
	limit, after, err := PageParams(ctx)
	if err != nil {
		return err
	}

	rows, next, err := c.Reserve.List(ctx.UserContext(), strings.TrimSpace(ctx.Query("q")), after, limit)
	if err != nil {
		return err
	}

	out := map[string]any{"items": rows, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = SignCursor(*next)
	}

	return Respond(ctx, 200, out)
}
func RegisterReserveActions(c *ActionController, reserve *usecase.ReserveUseCase, payment *usecase.PaymentUseCase) {
	reg := func(t string, f func(usecase.Tx, usecase.ActionInput) (json.RawMessage, error)) {
		c.Register(t, usecase.ActionHandler{Cashier: true, Apply: f})
	}

	reg("reserve.release", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			OrderID         string `json:"order_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if decodePayload(in.Payload, &p) != nil || p.OrderID == "" {
			return nil, model.ErrInvalidAction
		}
		return result(payment.ReleaseReserve(tx, p.OrderID, p.ExpectedVersion))
	})

	reg("reserve.confirm", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			OrderID            string   `json:"order_id"`
			ExpectedVersion    int64    `json:"expected_version"`
			UnavailableItemIDs []string `json:"unavailable_item_ids"`
		}
		if decodePayload(in.Payload, &p) != nil || p.OrderID == "" {
			return nil, model.ErrInvalidAction
		}
		return result(reserve.Confirm(tx, usecase.ConfirmReserveCommand{OrderID: p.OrderID, ExpectedVersion: p.ExpectedVersion, UnavailableItemIDs: p.UnavailableItemIDs, ActorID: in.Actor.ID, At: time.Now().UTC()}))
	})
}
