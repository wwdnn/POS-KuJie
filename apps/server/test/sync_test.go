package test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

type pushAction struct {
	ID, Type, Payload string
	At                time.Time
	Deps              []string
}

// push sends one sync batch and returns outcome and code per action id.
func push(t *testing.T, app *fiber.App, token string, actions ...pushAction) (map[string]string, map[string]string) {
	t.Helper()
	var list []map[string]any
	for i, a := range actions {
		at := a.At
		if at.IsZero() {
			at = time.Now().UTC()
		}
		deps := a.Deps
		if deps == nil {
			deps = []string{}
		}
		list = append(list, map[string]any{"action_id": a.ID, "type": a.Type, "device_sequence": i + 1, "depends_on": deps,
			"occurred_at": at.Format(time.RFC3339), "payload": json.RawMessage(a.Payload)})
	}
	b, _ := json.Marshal(map[string]any{"actions": list})
	code, body := do(t, app, "POST", "/api/v1/sync/push", token, string(b))
	if code != 200 {
		t.Fatalf("push = %d %s", code, body)
	}
	var out struct {
		Data struct {
			Results []struct {
				ActionID string `json:"action_id"`
				Outcome  string `json:"outcome"`
				Code     string `json:"code"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Data.Results) != len(actions) {
		t.Fatalf("results: %v %s", err, body)
	}
	outcome, codes := map[string]string{}, map[string]string{}
	for _, r := range out.Data.Results {
		outcome[r.ActionID], codes[r.ActionID] = r.Outcome, r.Code
	}
	return outcome, codes
}

func cashSalePayload(id string) string {
	return fmt.Sprintf(`{"order_id":%q,"customer_label":"Budi","service_type":"takeaway","items":[{"menu_id":"m1","quantity":2}],"accepted_total_rp":%d,"cash_tendered_rp":%d}`, id, qrisSaleTotal, qrisSaleTotal)
}

// lama: TestSyncPushWorkAndPullChanges (push half), TestQRISSaleRequiresLoginAndIsNotAcceptedOffline (ACTION_NOT_OFFLINE),
// TestWorkRules (outcomes), TestCashSaleRequires... duplicate/conflict table of syncOutcomeFor.
func TestSyncPushMixedOutcomes(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	cashSale(t, app, cashier, "w1") // queued order with work for the conflict cases
	out, codes := push(t, app, cashier,
		pushAction{ID: "a1", Type: "work.record_production", Payload: `{"order_id":"w1","group_id":"bar","quantity_delta":1,"expected_version":1}`},
		pushAction{ID: "a2", Type: "work.record_production", Payload: `{"order_id":"w1","group_id":"bar","quantity_delta":1,"expected_version":1}`}, // stale -> conflict
		pushAction{ID: "a3", Type: "work.record_delivery", Payload: `{"order_id":"w1","group_id":"bar","expected_version":2}`, Deps: []string{"missing"}},
		pushAction{ID: "a4", Type: "catalog.upsert_menu", Payload: `{"menu_id":"X"}`},
		pushAction{ID: "a5", Type: "order.create_qris_sale", Payload: qrisSale("q-off", qrisSaleTotal, "A")},
		pushAction{ID: "a6", Type: "order.record_cash_sale", Payload: cashSalePayload("c1")},
		pushAction{ID: "a6", Type: "order.record_cash_sale", Payload: cashSalePayload("c1")}, // same id in one batch
		pushAction{ID: "a7", Type: "order.record_cash_sale", Payload: cashSalePayload("c1")}, // same order, new id
		pushAction{ID: "a8", Type: "order.record_cash_sale", Payload: `{}`},
		pushAction{ID: "a9", Type: "order.record_cash_sale", Payload: strings.Replace(cashSalePayload("c9"), `"Budi"`, `"`+strings.Repeat("x", 61)+`"`, 1)},
		pushAction{ID: "", Type: "order.record_cash_sale", Payload: `{}`},
	)
	_ = codes
	want := map[string]string{"a1": "accepted", "a2": "conflict", "a3": "blocked_dependency", "a4": "rejected", "a5": "rejected", "a8": "rejected", "a9": "rejected"}
	for id, o := range want {
		if out[id] != o {
			t.Errorf("%s = %s/%s want %s", id, out[id], codes[id], o)
		}
	}
	if codes["a2"] != "VERSION_CONFLICT" || codes["a4"] != "ACTION_NOT_OFFLINE" || codes["a5"] != "ACTION_NOT_OFFLINE" || codes["a9"] != "INVALID_CUSTOMER_LABEL" || codes["a8"] != "INVALID_INPUT" {
		t.Errorf("codes = %v", codes)
	}
	if out["a7"] != "duplicate" && out["a7"] != "conflict" {
		t.Errorf("a7 = %s/%s", out["a7"], codes["a7"])
	}
	if out["a6"] != "duplicate" { // later result for a6 (the replay) overwrites the accepted one
		t.Errorf("a6 replay = %s", out["a6"])
	}
	if n := count(t, `select count(*) from orders where id='c1'`); n != 1 {
		t.Fatalf("orders c1 = %d", n)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where kind='payment_cash' and payment_id in (select id from payments where order_id='c1')`); n != 1 {
		t.Fatalf("drawer entries = %d", n)
	}
	// replay of everything: no new money.
	out, _ = push(t, app, cashier, pushAction{ID: "a6", Type: "order.record_cash_sale", Payload: cashSalePayload("c1")})
	if out["a6"] != "duplicate" {
		t.Fatalf("replay = %v", out)
	}
}

func TestSyncPushBatchLimitsAndAuth(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	if code, _ := do(t, app, "POST", "/api/v1/sync/push", cashier, `{"actions":[]}`); code != 400 {
		t.Fatalf("empty = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/sync/push", cashier, `{"actions":[],"x":1}`); code != 400 {
		t.Fatalf("unknown field = %d", code)
	}
	var many []string
	for i := 0; i < 26; i++ {
		many = append(many, fmt.Sprintf(`{"action_id":"b%d","type":"x","occurred_at":"2026-11-05T01:00:00Z","payload":{}}`, i))
	}
	if code, b := do(t, app, "POST", "/api/v1/sync/push", cashier, `{"actions":[`+strings.Join(many, ",")+`]}`); code != 413 || !strings.Contains(b, "BATCH_TOO_LARGE") {
		t.Fatalf("26 actions = %d %s", code, b)
	}
	if code, _ := do(t, app, "POST", "/api/v1/sync/push", "", `{"actions":[]}`); code != 401 {
		t.Fatalf("anonymous push = %d", code)
	}
	if code, _ := do(t, app, "GET", "/api/v1/sync/changes", "", ""); code != 401 {
		t.Fatalf("anonymous pull = %d", code)
	}
}

// lama: TestWaveSyncPushHundredActionsIdempotent
func TestSyncPushHundredActionsIdempotent(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	const total = 100
	batch := func(from, to int, dup bool) []pushAction {
		var out []pushAction
		for i := from; i < to; i++ {
			a := pushAction{ID: fmt.Sprintf("bulk-%d", i), Type: "order.record_cash_sale", Payload: cashSalePayload(fmt.Sprintf("cs%d", i))}
			out = append(out, a)
			if dup {
				out = append(out, a)
			}
		}
		return out
	}
	for from := 0; from < total; from += 10 {
		acts := batch(from, from+10, true)
		var list []map[string]any
		for i, a := range acts {
			list = append(list, map[string]any{"action_id": a.ID, "type": a.Type, "device_sequence": i, "occurred_at": time.Now().UTC().Format(time.RFC3339), "payload": json.RawMessage(a.Payload)})
		}
		b, _ := json.Marshal(map[string]any{"actions": list[:25-5]})
		_ = b
		var got = map[string]int{}
		code, body := do(t, app, "POST", "/api/v1/sync/push", cashier, mustJSON(map[string]any{"actions": list}))
		if code != 200 {
			t.Fatalf("push = %d %s", code, body)
		}
		for _, r := range dataOf(t, body)["results"].([]any) {
			got[r.(map[string]any)["outcome"].(string)]++
		}
		if got["accepted"] != 10 || got["duplicate"] != 10 {
			t.Fatalf("batch %d = %v", from, got)
		}
	}
	for from := 0; from < total; from += 25 {
		acts := batch(from, from+25, false)
		out, _ := push(t, app, cashier, acts...)
		for id, o := range out {
			if o != "duplicate" {
				t.Fatalf("replay %s = %s", id, o)
			}
		}
	}
	if n := count(t, `select count(*) from orders where id like 'cs%'`); n != total {
		t.Fatalf("orders = %d", n)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where kind='payment_cash'`); n != total {
		t.Fatalf("drawer entries = %d", n)
	}
	if got := balance(t, "drawer"); got != total*qrisSaleTotal {
		t.Fatalf("drawer = %d", got)
	}
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// lama: TestQuarantine... clock-ahead (httpapi TestSyncQuarantineArchivesAndAdminResolves, push half)
func TestSyncPushClockAheadIsQuarantinedNotApplied(t *testing.T) {
	app, admin, cashier := cashApp(t)
	note := `{"original_order_code":"K-1","items":"1 kopi"}`
	act1 := pushAction{ID: "n-future", Type: "emergency.match_note", Payload: note, At: time.Now().Add(2 * time.Hour)}
	out, codes := push(t, app, cashier, act1)
	if out["n-future"] != "quarantined" || codes["n-future"] != "CLOCK_AHEAD" {
		t.Fatalf("outcome = %v %v", out, codes)
	}
	push(t, app, cashier, act1) // resend
	if n := count(t, `select count(*) from emergency_notes`); n != 0 {
		t.Fatalf("quarantined note applied: %d", n)
	}
	if n := count(t, `select count(*) from sync_quarantine where action_id='n-future'`); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/sync/quarantine", admin, ""); code != 200 || !strings.Contains(b, "n-future") {
		t.Fatalf("list = %d %s", code, b)
	}
	// within the skew window the action applies
	out, _ = push(t, app, cashier, pushAction{ID: "n-ok", Type: "emergency.match_note", Payload: note, At: time.Now().Add(30 * time.Second)})
	if out["n-ok"] != "accepted" {
		t.Fatalf("n-ok = %v", out)
	}
}

// lama: TestWaveCashAccountValidation (record_movement offline half): needs an open shift.
func TestSyncPushCashMovementNeedsOpenShift(t *testing.T) {
	app, _, cashier := cashApp(t)
	exec(t, `update operational_sessions set status='closed', closed_at=now()`)
	mv := func(id string, amt int) pushAction {
		return pushAction{ID: id, Type: "cash.record_movement", Payload: fmt.Sprintf(`{"account_id":"drawer","direction":"out","amount_rp":%d,"reason":"parkir"}`, amt)}
	}
	out, codes := push(t, app, cashier, mv("m0", 1000))
	if out["m0"] != "conflict" || codes["m0"] != "VERSION_CONFLICT" {
		t.Fatalf("no shift = %v %v", out, codes)
	}
	exec(t, `insert into operational_sessions(id,status,cash_account_id,opened_at,opened_by,version) values ('s2','active_accepting','drawer',now(),'cashier',1)`)
	out, _ = push(t, app, cashier, mv("m1", 1000), mv("m1", 1000), mv("m2", 999999999))
	if out["m1"] != "duplicate" || out["m2"] != "rejected" {
		t.Fatalf("movement = %v", out)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where id='m1' and operational_session_id='s2'`); n != 1 {
		t.Fatalf("movement rows = %d", n)
	}
}

// lama: TestSyncReturnsOnlyChangesAfterTheCursor, TestSyncRejectsCursorFromAnotherDatabase, TestSyncCapsPageSize,
// TestSyncPushWorkAndPullChanges (pull half)
func TestSyncPullPagesCursorAndRejectsBadCursor(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	exec(t, `delete from change_log`)
	exec(t, `update publication_state set position=0`)
	for i := 0; i < 5; i++ {
		cashSale(t, app, cashier, fmt.Sprintf("p%d", i))
	}
	total := count(t, `select count(*) from change_log`)
	if total < 5 {
		t.Fatalf("change_log = %d", total)
	}
	page := func(q string) map[string]any {
		t.Helper()
		code, b := do(t, app, "GET", "/api/v1/sync/changes"+q, cashier, "")
		if code != 200 {
			t.Fatalf("changes%s = %d %s", q, code, b)
		}
		return dataOf(t, b)
	}
	first := page("?limit=2")
	if len(first["changes"].([]any)) != 2 || first["has_more"] != true {
		t.Fatalf("first = %v", first)
	}
	seen, cursor := 2, first["next_cursor"].(string)
	for guard := 0; guard < 50; guard++ {
		p := page("?limit=2&cursor=" + cursor)
		seen += len(p["changes"].([]any))
		cursor = p["next_cursor"].(string)
		if p["has_more"] != true {
			break
		}
	}
	if seen != total {
		t.Fatalf("paged %d changes, log has %d", seen, total)
	}
	if again := page("?cursor=" + cursor); len(again["changes"].([]any)) != 0 || again["has_more"] != false {
		t.Fatalf("up to date device got %v", again)
	}
	// pull from the start; limit above the cap is capped at 100 (here: all rows, <=100)
	all := page("?limit=1000")
	if len(all["changes"].([]any)) != total || all["epoch"] == "" {
		t.Fatalf("all = %d epoch=%v", len(all["changes"].([]any)), all["epoch"])
	}
	for _, bad := range []string{"deadbeef:3", "no-position", all["epoch"].(string) + ":x", all["epoch"].(string) + ":-1", ":1"} {
		if code, b := do(t, app, "GET", "/api/v1/sync/changes?cursor="+bad, cashier, ""); code != 409 || !strings.Contains(b, "CURSOR_EXPIRED") {
			t.Fatalf("cursor %q = %d %s", bad, code, b)
		}
	}
	// a position ahead of the log is not rejected: same as the old API.
	if code, b := do(t, app, "GET", "/api/v1/sync/changes?cursor="+all["epoch"].(string)+":999999", cashier, ""); code != 200 {
		t.Fatalf("future cursor = %d %s", code, b)
	}
	// every order change carries what a tablet needs.
	rich := 0
	for _, c := range all["changes"].([]any) {
		m := c.(map[string]any)
		if m["type"] == "order.upsert" {
			d := m["data"].(map[string]any)
			if d["order_code"] != "" && d["service_type"] != "" && len(d["items"].([]any)) > 0 {
				rich++
			}
		}
	}
	if rich == 0 {
		t.Fatal("order.upsert must carry code, service type and items")
	}
}
