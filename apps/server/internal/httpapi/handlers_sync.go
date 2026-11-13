package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func (a *API) mountSync(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/sync/push", a.syncPush)
	mux.HandleFunc("GET /api/v1/sync/changes", a.syncChanges)
	mux.HandleFunc("GET /api/v1/staff/events", a.staffEvents)
	mux.HandleFunc("GET /api/v1/staff/orders/{id}/progress", a.orderProgress)
}

type syncEnvelope struct {
	ActionID    string           `json:"action_id"`
	Type        string           `json:"type"`
	Sequence    int64            `json:"device_sequence"`
	DependsOn   []string         `json:"depends_on"`
	OccurredAt  time.Time        `json:"occurred_at"`
	Payload     json.RawMessage  `json:"payload"`
	ExpectedVer map[string]int64 `json:"expected_versions"`
}

func (a *API) syncPush(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var batch struct {
		Actions []syncEnvelope `json:"actions"`
	}
	if decode(r, &batch) != nil || len(batch.Actions) == 0 {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Batch kosong atau format salah.")
		return
	}
	if len(batch.Actions) > application.MaxPushBatch {
		problem(w, 413, "BATCH_TOO_LARGE", "Batch terlalu besar", fmt.Sprintf("Maksimal %d aksi per batch.", application.MaxPushBatch))
		return
	}
	allow := application.SyncPushTypes()
	done := map[string]bool{}
	results := make([]application.SyncOutcome, 0, len(batch.Actions))
	for _, env := range batch.Actions {
		outcome := a.applySyncEnvelope(r.Context(), u, env, allow, done)
		results = append(results, outcome)
		if outcome.Outcome == "accepted" || outcome.Outcome == "duplicate" {
			done[env.ActionID] = true
		}
	}
	respond(w, r, 200, map[string]any{"results": results})
}

// applySyncEnvelope runs one offline action. Every branch goes through a use
// case so a replayed phone batch obeys the same locking and idempotency rules
// as a live request from the counter.
func (a *API) applySyncEnvelope(ctx context.Context, u domain.StaffUser, env syncEnvelope, allow map[string]bool, done map[string]bool) application.SyncOutcome {
	for _, dep := range env.DependsOn {
		if !done[dep] {
			return application.SyncOutcome{ActionID: env.ActionID, Outcome: "blocked_dependency"}
		}
	}
	if env.ActionID == "" || env.Type == "" || len(env.Payload) == 0 || env.OccurredAt.IsZero() {
		return application.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", DurablyArchived: true, Code: "INVALID_INPUT"}
	}
	now := time.Now().UTC()
	if env.OccurredAt.After(now.Add(application.MaxClockSkew)) { // FR96: archived, not applied
		if err := a.services.Quarantine.Archive(ctx, application.QuarantinedAction{ActionID: env.ActionID, ActionType: env.Type, ActorID: u.ID,
			OccurredAt: env.OccurredAt.UTC(), ReceivedAt: now, Payload: env.Payload, Reason: "CLOCK_AHEAD"}); err != nil {
			return application.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", Code: "INTERNAL_ERROR"}
		}
		return application.SyncOutcome{ActionID: env.ActionID, Outcome: "quarantined", DurablyArchived: true, Code: "CLOCK_AHEAD"}
	}
	if !allow[env.Type] {
		return application.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", DurablyArchived: true, Code: "ACTION_NOT_OFFLINE"}
	}
	var err error
	switch env.Type {
	case "work.record_production":
		var p struct {
			OrderID         string `json:"order_id"`
			GroupID         string `json:"group_id"`
			QuantityDelta   int64  `json:"quantity_delta"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			_, err = a.services.Fulfillment.RecordProduction(ctx, application.RecordProductionCommand{
				RecordID: env.ActionID, OrderID: p.OrderID, GroupID: p.GroupID, ActorID: u.ID,
				Quantity: p.QuantityDelta, ExpectedVersion: p.ExpectedVersion, At: now,
			})
		}
	case "work.record_dispatch":
		var p struct {
			OrderID string `json:"order_id"`
			GroupID string `json:"group_id"`
			Method  string `json:"method"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			_, err = a.services.Dispatch.Record(ctx, application.DispatchCommand{
				DispatchID: env.ActionID, OrderID: p.OrderID, GroupID: p.GroupID,
				Method: p.Method, ActorID: u.ID, At: now,
			})
		}
	case "work.record_delivery":
		var p struct {
			OrderID         string `json:"order_id"`
			GroupID         string `json:"group_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			_, err = a.services.Fulfillment.RecordDelivery(ctx, application.RecordDeliveryCommand{
				RecordID: env.ActionID, OrderID: p.OrderID, GroupID: p.GroupID,
				ActorID: u.ID, ExpectedVersion: p.ExpectedVersion, At: now,
			})
		}
	case "print.record_job", "print.record_attempt":
		if a.printOff {
			return application.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", DurablyArchived: true, Code: "CAPABILITY_OFF"}
		}
		err = a.recordPrint(ctx, u, env)
	case "emergency.match_note":
		var p domain.EmergencyNote
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			p.ID = env.ActionID
			p.CreatedBy = u.ID
			_, err = a.services.Dispatch.AddNote(ctx, p)
		}
	case "menu.set_availability":
		var p struct {
			MenuID          string `json:"menu_id"`
			Available       *bool  `json:"available"`
			SoldOut         *bool  `json:"sold_out"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			if p.Available == nil && p.SoldOut == nil {
				err = application.ErrInvalidAction
			} else {
				available := p.Available != nil && *p.Available
				if p.Available == nil {
					available = !*p.SoldOut
				}
				_, err = a.services.CatalogAdmin.SetAvailability(ctx, p.MenuID, available, p.ExpectedVersion)
			}
		}
	case "order.record_cash_sale":
		var p struct {
			OrderID         string             `json:"order_id"`
			TableID         string             `json:"table_id"`
			ServiceType     domain.ServiceType `json:"service_type"`
			CustomerLabel   *string            `json:"customer_label"`
			AcceptedTotalRp int64              `json:"accepted_total_rp"`
			CashTenderedRp  int64              `json:"cash_tendered_rp"`
			PolicyRevision  int64              `json:"policy_revision"`
			Items           []struct {
				MenuID    string   `json:"menu_id"`
				Quantity  int      `json:"quantity"`
				OptionIDs []string `json:"option_ids"`
				Notes     string   `json:"notes"`
			} `json:"items"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			var label string
			// Outbox lama tanpa field: fallback '' (FR122), bukan ditolak.
			if label, err = application.CustomerLabel(p.CustomerLabel, true); err != nil {
				return application.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", DurablyArchived: true, Code: "INVALID_CUSTOMER_LABEL"}
			}
			command := application.CashSaleCommand{CustomerLabel: label,
				OrderID: p.OrderID, PaymentID: env.ActionID + "-payment", MovementID: env.ActionID + "-movement",
				TableID: p.TableID, ServiceType: p.ServiceType, AcceptedTotalRp: p.AcceptedTotalRp,
				CashTenderedRp: p.CashTenderedRp, PolicyRevision: p.PolicyRevision,
				ActorID: u.ID, ActorRole: string(u.Role), At: now,
			}
			for index, item := range p.Items {
				command.Items = append(command.Items, application.CashSaleItem{
					ItemID: fmt.Sprintf("%s-%d", p.OrderID, index+1), MenuID: item.MenuID,
					Quantity: item.Quantity, OptionIDs: item.OptionIDs, Notes: item.Notes,
				})
			}
			_, err = a.services.CashSale.RecordSale(ctx, command)
		}
	case "payment.record_cash":
		var p struct {
			OrderID        string `json:"order_id"`
			CashTenderedRp int64  `json:"cash_tendered_rp"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			_, err = a.services.CashSale.RecordPayment(ctx, application.CashPaymentCommand{
				OrderID: p.OrderID, PaymentID: env.ActionID + "-payment", MovementID: env.ActionID + "-movement",
				CashTenderedRp: p.CashTenderedRp, ActorID: u.ID, ActorRole: string(u.Role), At: now,
			})
		}
	case "cash.record_movement":
		var p struct {
			AccountID  string    `json:"account_id"`
			Direction  string    `json:"direction"`
			AmountRp   int64     `json:"amount_rp"`
			Reason     string    `json:"reason"`
			OccurredAt time.Time `json:"occurred_at"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			var session *domain.OperationalSession
			if session, err = a.services.OperationalSession.Current(ctx); err == nil && session != nil {
				_, err = a.services.Cash.RecordManualMovement(ctx, application.ManualCashMovementCommand{
					MovementID: env.ActionID, AccountID: p.AccountID, SessionID: session.ID,
					Direction: p.Direction, AmountRp: p.AmountRp, Reason: p.Reason,
					ActorID: u.ID, ActorRole: string(u.Role), At: p.OccurredAt,
				})
			} else if err == nil {
				err = application.ErrNoOpenSession
			}
		}
	default:
		err = application.ErrInvalidAction
	}
	return syncOutcomeFor(env.ActionID, err)
}

// syncOutcomeFor decides whether the phone should retry. A conflict means the
// device is behind and must refresh; a rejection is final, so retrying it
// forever would only keep a broken action in the queue.
func syncOutcomeFor(actionID string, err error) application.SyncOutcome {
	switch {
	case err == nil:
		return application.SyncOutcome{ActionID: actionID, Outcome: "accepted", BusinessApplied: true, DurablyArchived: true}
	case errors.Is(err, application.ErrDuplicateCashSale), errors.Is(err, application.ErrActionIDReused), errors.Is(err, application.ErrDuplicatePrint):
		return application.SyncOutcome{ActionID: actionID, Outcome: "duplicate", BusinessApplied: true, DurablyArchived: true}
	case errors.Is(err, application.ErrPaperNumberUsed):
		return application.SyncOutcome{ActionID: actionID, Outcome: "conflict", DurablyArchived: true, Code: "PAPER_NUMBER_USED"}
	case errors.Is(err, application.ErrFulfillmentConflict), errors.Is(err, application.ErrNotQueued),
		errors.Is(err, application.ErrOrderingClosed), errors.Is(err, application.ErrNoOpenSession),
		errors.Is(err, application.ErrVersionConflict), errors.Is(err, application.ErrPrintFinal):
		return application.SyncOutcome{ActionID: actionID, Outcome: "conflict", DurablyArchived: true, Code: "VERSION_CONFLICT"}
	default:
		return application.SyncOutcome{ActionID: actionID, Outcome: "rejected", DurablyArchived: true, Code: "INVALID_INPUT"}
	}
}

func (a *API) syncChanges(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	limit := 0
	fmt.Sscanf(r.URL.Query().Get("limit"), "%d", &limit)
	page, err := a.services.Sync.Since(r.Context(), r.URL.Query().Get("cursor"), limit)
	if err != nil {
		problem(w, 409, "CURSOR_EXPIRED", "Cursor tidak berlaku", "Epoch berubah; lakukan bootstrap ulang.")
		return
	}
	respond(w, r, 200, map[string]any{"epoch": page.Epoch, "changes": page.Changes, "next_cursor": page.Cursor, "has_more": page.HasMore})
}

func (a *API) staffEvents(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Streaming tidak didukung.")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	// ponytail: tablets poll the change feed on this tick instead of being
	// pushed to. Swap for LISTEN/NOTIFY when the poll cost shows up.
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	page, err := a.services.Sync.Since(r.Context(), "", 1)
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Umpan perubahan tidak dapat dibaca.")
		return
	}
	cursor := page.Cursor
	fmt.Fprintf(w, "event: ready\ndata: {\"epoch\":%q,\"cursor\":%q}\n\n", page.Epoch, cursor)
	flusher.Flush()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case <-ticker.C:
			next, err := a.services.Sync.Since(r.Context(), cursor, 1)
			if err != nil || len(next.Changes) == 0 {
				continue
			}
			cursor = next.Cursor
			fmt.Fprintf(w, "event: changes_available\ndata: {\"cursor\":%q}\n\n", cursor)
			flusher.Flush()
		}
	}
}

func (a *API) orderProgress(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	items, err := a.services.Query.Progress(r.Context(), r.PathValue("id"))
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Progres tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, map[string]any{"items": items})
}
