package http

import (
	"encoding/json"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/usecase"
)

type QuarantineController struct{ Quarantine *usecase.QuarantineUseCase }

func NewQuarantineController(q *usecase.QuarantineUseCase) *QuarantineController {
	return &QuarantineController{Quarantine: q}
}

// List is FR96: archived-but-unapplied offline actions. Admin only (route guard).
func (c *QuarantineController) List(ctx *fiber.Ctx) error {
	limit, after, err := PageParams(ctx)
	if err != nil {
		return err
	}
	rows, next, err := c.Quarantine.List(ctx.UserContext(), ctx.Query("status"), after, limit)
	if err != nil {
		return err
	}
	out := map[string]any{"items": rows, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = SignCursor(*next)
	}
	return Respond(ctx, fiber.StatusOK, out)
}

// RegisterQuarantineActions adds sync.resolve_quarantine: admin only (FR96).
func RegisterQuarantineActions(c *ActionController, q *usecase.QuarantineUseCase) {
	c.Register("sync.resolve_quarantine", usecase.ActionHandler{Cashier: false, Apply: func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			ActionID string `json:"action_id"`
			Decision string `json:"decision"`
			Note     string `json:"note"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(q.Resolve(tx, p.ActionID, p.Decision, in.Actor.ID, p.Note, time.Now().UTC()))
	}})
}
