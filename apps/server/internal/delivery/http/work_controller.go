package http

import (
	"encoding/json"
	"time"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/usecase"
)

// RegisterWorkActions adds work.record_production, work.record_dispatch,
// work.record_delivery and emergency.match_note (cashier and admin).
func RegisterWorkActions(c *ActionController, work *usecase.WorkUseCase) {
	reg := func(t string, f func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error)) {
		c.Register(t, usecase.ActionHandler{Cashier: true, Apply: f})
	}
	reg("work.record_production", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			OrderID         string `json:"order_id"`
			GroupID         string `json:"group_id"`
			QuantityDelta   int64  `json:"quantity_delta"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(work.RecordProduction(tx, usecase.RecordProductionCommand{RecordID: in.ActionID, OrderID: p.OrderID, GroupID: p.GroupID,
			ActorID: in.Actor.ID, Quantity: p.QuantityDelta, ExpectedVersion: p.ExpectedVersion, At: time.Now().UTC()}))
	})
	reg("work.record_dispatch", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			OrderID string `json:"order_id"`
			GroupID string `json:"group_id"`
			Method  string `json:"method"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(work.RecordDispatch(tx, usecase.DispatchCommand{DispatchID: in.ActionID, OrderID: p.OrderID, GroupID: p.GroupID,
			Method: p.Method, ActorID: in.Actor.ID, At: time.Now().UTC()}))
	})
	reg("work.record_delivery", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			OrderID         string `json:"order_id"`
			GroupID         string `json:"group_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(work.RecordDelivery(tx, usecase.RecordDeliveryCommand{RecordID: in.ActionID, OrderID: p.OrderID, GroupID: p.GroupID,
			ActorID: in.Actor.ID, ExpectedVersion: p.ExpectedVersion, At: time.Now().UTC()}))
	})
	reg("emergency.match_note", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p entity.EmergencyNoteView
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		p.ID, p.CreatedBy = in.ActionID, in.Actor.ID
		if p.CreatedAt.IsZero() { // old code stored 0001-01-01 here; the real time is what the kitchen needs
			p.CreatedAt = time.Now().UTC()
		}
		return result(work.AddNote(tx, p))
	})
}
