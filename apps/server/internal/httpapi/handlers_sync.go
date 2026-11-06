package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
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

func (a *API) feed() *store.SyncFeed {
	if a.cust == nil {
		a.customer()
	}
	return a.cust.customers.Feed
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
	if len(batch.Actions) > store.MaxPushBatch {
		problem(w, 413, "BATCH_TOO_LARGE", "Batch terlalu besar", fmt.Sprintf("Maksimal %d aksi per batch.", store.MaxPushBatch))
		return
	}
	allow := store.SyncPushTypes()
	done := map[string]bool{}
	results := make([]store.SyncOutcome, 0, len(batch.Actions))
	for _, env := range batch.Actions {
		outcome := a.applySyncEnvelope(r.Context(), u, env, allow, done)
		results = append(results, outcome)
		if outcome.Outcome == "accepted" || outcome.Outcome == "duplicate" {
			done[env.ActionID] = true
		}
	}
	respond(w, r, 200, map[string]any{"results": results})
}

func (a *API) applySyncEnvelope(ctx context.Context, u domain.StaffUser, env syncEnvelope, allow map[string]bool, done map[string]bool) store.SyncOutcome {
	blocked := false
	for _, dep := range env.DependsOn {
		if !done[dep] {
			blocked = true
			break
		}
	}
	if blocked {
		return store.SyncOutcome{ActionID: env.ActionID, Outcome: "blocked_dependency", BusinessApplied: false, DurablyArchived: false}
	}
	if env.ActionID == "" || env.Type == "" || len(env.Payload) == 0 || env.OccurredAt.IsZero() {
		return store.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", BusinessApplied: false, DurablyArchived: true, Code: "INVALID_INPUT"}
	}
	if !allow[env.Type] {
		return store.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", BusinessApplied: false, DurablyArchived: true, Code: "ACTION_NOT_OFFLINE"}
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
			_, err = a.cust.customers.RecordProduction(ctx, p.OrderID, p.GroupID, p.QuantityDelta, p.ExpectedVersion, time.Now().UTC())
		}
	case "work.record_dispatch":
		var p struct {
			OrderID string `json:"order_id"`
			GroupID string `json:"group_id"`
			Method  string `json:"method"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			_, err = a.cust.customers.RecordDispatch(ctx, p.OrderID, p.GroupID, p.Method, time.Now().UTC())
		}
	case "work.record_delivery":
		var p struct {
			OrderID         string `json:"order_id"`
			GroupID         string `json:"group_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			_, _, err = a.cust.customers.RecordDelivery(ctx, p.OrderID, p.GroupID, p.ExpectedVersion, time.Now().UTC())
		}
	case "emergency.match_note":
		var p domain.EmergencyNote
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			p.CreatedBy = u.ID
			_, err = a.cust.customers.AddEmergencyNote(ctx, p)
		}
	case "menu.set_availability":
		cmd := store.Action{ID: env.ActionID, Type: env.Type, Payload: env.Payload, OccurredAt: env.OccurredAt}
		_, err = a.store.ApplyAction(ctx, u, cmd)
	case "order.record_issue":
		var p struct {
			OrderID string `json:"order_id"`
			ItemID  string `json:"item_id"`
			Reason  string `json:"reason"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil && (p.OrderID == "" || p.Reason == "") {
			err = store.ErrInvalid
		}
		if err == nil {
			a.feed().Append("order.issue", p.OrderID, 1, json.RawMessage(env.Payload))
		}
		// ponytail: issue lands in changelog only; review UI lands in P6.
	case "order.record_cash_sale":
		var p struct {
			OrderID         string               `json:"order_id"`
			TableID         string               `json:"table_id"`
			ServiceType     domain.ServiceType   `json:"service_type"`
			Items           []store.NewOrderItem `json:"items"`
			AcceptedTotalRp int64                `json:"accepted_total_rp"`
			CashTenderedRp  int64                `json:"cash_tendered_rp"`
			PolicyRevision  int64                `json:"policy_revision"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			var sess domain.OperationalSession
			sess, err = a.store.CurrentSession(ctx)
			if err == nil {
				_, err = a.customer().customers.RecordCashSale(ctx, store.CounterCashSale{
					ActionID: env.ActionID, Actor: u, Session: sess,
					Catalog: a.store.CatalogSnapshot(ctx), Ledger: a.ledger(),
					OrderID: p.OrderID, TableID: p.TableID, ServiceType: p.ServiceType,
					Items: p.Items, AcceptedTotalRp: p.AcceptedTotalRp,
					CashTenderedRp: p.CashTenderedRp, PolicyRevision: p.PolicyRevision,
				})
			}
		}
	case "payment.record_cash":
		var p struct {
			OrderID        string `json:"order_id"`
			CashTenderedRp int64  `json:"cash_tendered_rp"`
		}
		if err = json.Unmarshal(env.Payload, &p); err == nil {
			_, err = a.customer().customers.RecordCashPayment(ctx, u, p.OrderID, p.CashTenderedRp, a.ledger(), time.Now().UTC())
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
			_, err = a.ledger().RecordManualMovement(ctx, domain.CashMovement{
				AccountID: p.AccountID, Direction: p.Direction,
				AmountRp: p.AmountRp, Kind: map[bool]string{true: "manual_out", false: "manual_in"}[p.Direction == "out"],
				Reason: p.Reason, RecordedBy: u.ID, Role: string(u.Role), OccurredAt: p.OccurredAt,
			})
		}
	default:
		err = store.ErrInvalid
	}
	if err != nil && errors.Is(err, store.ErrIdempotency) {
		// same action id, different content: rejected, not conflict
		return store.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", BusinessApplied: false, DurablyArchived: true, Code: "IDEMPOTENCY_KEY_REUSED"}
	}
	out := store.OutcomesFor(err)
	out.ActionID = env.ActionID
	return out
}

var _ = domain.Admin

func (a *API) syncChanges(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	limit := 0
	fmt.Sscanf(r.URL.Query().Get("limit"), "%d", &limit)
	changes, next, hasMore, err := a.feed().Since(r.URL.Query().Get("cursor"), limit)
	if err != nil {
		problem(w, 409, "CURSOR_EXPIRED", "Cursor tidak berlaku", "Epoch berubah; lakukan bootstrap ulang.")
		return
	}
	respond(w, r, 200, map[string]any{"epoch": a.feed().Epoch(), "changes": changes, "next_cursor": next, "has_more": hasMore})
}

func (a *API) staffEvents(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	fl, cancel := a.feed().Subscribe()
	if fl == nil {
		problem(w, 503, "TOO_MANY_STREAMS", "Sibuk", "Terlalu banyak koneksi notifikasi.")
		return
	}
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	heartbeats := time.NewTicker(15 * time.Second)
	defer heartbeats.Stop()
	flusher, ok := w.(http.Flusher)
	if !ok {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Streaming tidak didukung.")
		return
	}
	cursor := a.feed().Cursor()
	fmt.Fprintf(w, "event: ready\ndata: {\"epoch\":%q,\"cursor\":%q}\n\n", a.feed().Epoch(), cursor)
	flusher.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeats.C:
			fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case <-fl:
			next := a.feed().Cursor()
			if next == cursor {
				continue
			}
			cursor = next
			fmt.Fprintf(w, "event: changes_available\ndata: {\"cursor\":%q}\n\n", cursor)
			flusher.Flush()
		}
	}
}

func (a *API) orderProgress(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	items := a.cust.customers.ProgressFor(r.Context(), r.PathValue("id"))
	if items == nil {
		items = []domain.WorkProgress{}
	}
	respond(w, r, 200, map[string]any{"items": items})
}
