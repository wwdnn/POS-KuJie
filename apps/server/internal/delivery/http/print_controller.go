package http

import (
	"encoding/json"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type PrintController struct{ Print *usecase.PrintUseCase }

func NewPrintController(p *usecase.PrintUseCase) *PrintController { return &PrintController{Print: p} }

func (c *PrintController) ForOrder(ctx *fiber.Ctx) error {
	jobs, err := c.Print.ForOrder(ctx.UserContext(), ctx.Params("id"))
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{"items": jobs})
}

// RegisterPrintActions adds print.record_job and print.record_attempt (cashier and admin).
// The action id is the job or attempt id, so a resent record is recognised by the stored
// row. The actor is always the logged-in user, never the payload. off = PRINT_AUDIT_ENABLED=false.
func RegisterPrintActions(c *ActionController, print *usecase.PrintUseCase, off bool) {
	c.Register("print.record_job", usecase.ActionHandler{Cashier: true, Apply: func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		if off {
			return nil, model.ErrCapabilityOff
		}
		var p struct {
			OrderID        string          `json:"order_id"`
			Kind           string          `json:"kind"`
			Payload        json.RawMessage `json:"payload"`
			OriginalJobID  string          `json:"original_job_id"`
			PrinterAddress string          `json:"printer_address"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, model.ErrInvalidPrint
		}
		return result(struct{}{}, print.RecordJob(tx, domain.PrintJob{ID: in.ActionID, OrderID: p.OrderID, Kind: p.Kind, Payload: p.Payload,
			OriginalJobID: p.OriginalJobID, PrinterAddress: p.PrinterAddress, CreatedBy: in.Actor.ID}))
	}})
	c.Register("print.record_attempt", usecase.ActionHandler{Cashier: true, Apply: func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		if off {
			return nil, model.ErrCapabilityOff
		}
		var p domain.PrintAttempt
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, model.ErrInvalidPrint
		}
		p.ID, p.ActorID = in.ActionID, in.Actor.ID
		return result(struct{}{}, print.RecordAttempt(tx, p))
	}})
}
