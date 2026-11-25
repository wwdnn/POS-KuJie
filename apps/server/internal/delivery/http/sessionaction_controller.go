package http

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

func randomToken() string { var b [16]byte; _, _ = rand.Read(b[:]); return hex.EncodeToString(b[:]) }

func RegisterSessionActions(c *ActionController, sessions *usecase.OperationalSessionUseCase) {
	reg := func(t string, f func(usecase.Tx, usecase.ActionInput) (json.RawMessage, error)) {
		c.Register(t, usecase.ActionHandler{Cashier: true, Apply: f})
	}

	reg("session.open", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			SessionID        string `json:"session_id"`
			CashAccountID    string `json:"cash_account_id"`
			PhysicalAmountRp int64  `json:"physical_amount_rp"`
			DifferenceReason string `json:"difference_reason"`
		}
		if decodePayload(in.Payload, &p) != nil {
			return nil, model.ErrInvalidAction
		}
		return result(sessions.Open(tx, usecase.OpenSessionCommand{SessionID: p.SessionID, MovementID: p.SessionID + "-opening", CashAccountID: p.CashAccountID, PhysicalAmountRp: p.PhysicalAmountRp, DifferenceReason: p.DifferenceReason, ActorID: in.Actor.ID, ActorRole: in.Actor.Role, At: time.Now().UTC()}))
	})

	transition := func(from, to string) func(usecase.Tx, usecase.ActionInput) (json.RawMessage, error) {
		return func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
			var p struct {
				SessionID       string `json:"session_id"`
				ExpectedVersion int64  `json:"expected_version"`
			}
			if decodePayload(in.Payload, &p) != nil {
				return nil, model.ErrInvalidAction
			}
			return result(sessions.Transition(tx, p.SessionID, from, to, p.ExpectedVersion, time.Now().UTC()))
		}
	}

	reg("session.stop_orders", transition(string(entity.ActiveAccepting), string(entity.StoppedAccepting)))
	reg("session.resume_orders", transition(string(entity.StoppedAccepting), string(entity.ActiveAccepting)))
	reg("session.close", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			SessionID        string                    `json:"session_id"`
			ExpectedVersion  int64                     `json:"expected_version"`
			FinalCountID     string                    `json:"final_count_id"`
			ReserveDecisions []usecase.ReserveDecision `json:"reserve_decisions"`
		}
		if decodePayload(in.Payload, &p) != nil || p.FinalCountID == "" {
			return nil, model.ErrInvalidAction
		}
		for i := range p.ReserveDecisions {
			if p.ReserveDecisions[i].RefundID == "" {
				p.ReserveDecisions[i].RefundID = randomToken()
			}
		}
		return result(sessions.Close(tx, p.SessionID, p.ExpectedVersion, p.FinalCountID, p.ReserveDecisions, in.Actor.ID, time.Now().UTC()))
	})
}
