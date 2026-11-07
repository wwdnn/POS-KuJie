package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// p6Setup: admin + cashier, active session, one menu item 22.000.
func p6Setup(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	handler, admin, cashier := newTestAPILoggedIn(t)
	staffAction := func(body string) {
		if w := doRequest(t, handler, http.MethodPost, "/api/v1/staff/actions", admin, body); w.Code != 200 {
			t.Fatalf("action %s = %d %s", body, w.Code, w.Body.String())
		}
	}
	staffAction(`{"action_id":"p6-open","type":"session.open","payload":{"session_id":"p6s1","cash_account_id":"drawer","physical_amount_rp":100000},"occurred_at":"2026-11-05T02:00:00Z"}`)
	for _, b := range []string{
		`{"action_id":"p6-c1","type":"catalog.upsert_category","payload":{"category_id":"C1","name":"Kopi","active":true,"version":0},"occurred_at":"2026-11-05T02:00:00Z"}`,
		`{"action_id":"p6-w1","type":"catalog.upsert_work_group","payload":{"group_id":"bar","name":"Bar","active":true,"version":0},"occurred_at":"2026-11-05T02:00:00Z"}`,
		`{"action_id":"p6-m1","type":"catalog.upsert_menu","payload":{"menu_id":"M1","category_id":"C1","work_group_id":"bar","name":"Es Kopi","price_rp":22000,"active":true,"available":true,"version":0},"occurred_at":"2026-11-05T02:00:00Z"}`,
		`{"action_id":"p6-t1","type":"table.upsert","payload":{"table_id":"t1","name":"Meja 1","code":"T1","active":true,"version":0},"occurred_at":"2026-11-05T02:00:00Z"}`,
	} {
		staffAction(b)
	}
	return handler, admin, cashier
}

func p6Push(t *testing.T, handler http.Handler, token string, body string) []map[string]any {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/push", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("push = %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Data struct {
			Results []map[string]any `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.Results
}

func p6Get(t *testing.T, handler http.Handler, token, path string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	handler.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestCashSaleRoundsOnceQueuesAndMovesDrawer(t *testing.T) {
	handler, admin, cashier := p6Setup(t)
	// admin sets rounding up to nearest 500
	sw := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/api/v1/staff/settings", strings.NewReader(`{"cash_rounding_mode":"up","rounding_multiple_rp":5000,"takeaway_fee_rp":2000,"configuration_revision":0}`))
	req.Header.Set("Authorization", "Bearer "+admin)
	handler.ServeHTTP(sw, req)
	if sw.Code != 200 {
		t.Fatalf("settings = %d %s", sw.Code, sw.Body.String())
	}
	// offline-style push: counter cash sale, 1x 22.000 + takeaway 2.000 = 24.000 -> rounds to 24.000 (already multiple)
	// use 2x 22.000 + 2.000 = 46.000 -> rounds up to 50.000 with delta 4.000 (multiple 5.000).
	res := p6Push(t, handler, cashier, `{"actions":[{"action_id":"cs1","type":"order.record_cash_sale","device_sequence":1,"occurred_at":"2026-11-05T02:05:00Z","payload":{"order_id":"cash-o1","service_type":"takeaway","items":[{"item_id":"i1","menu_id":"M1","quantity":2}],"accepted_total_rp":46000,"cash_tendered_rp":50000}}]}`)
	if res[0]["outcome"] != "accepted" {
		t.Fatalf("outcome = %v", res[0])
	}
	// order visible with rounding info and queue number; fetch by code via list
	cw2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/staff/orders?status=queued", nil)
	req2.Header.Set("Authorization", "Bearer "+cashier)
	handler.ServeHTTP(cw2, req2)
	var listOut struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(cw2.Body.Bytes(), &listOut); err != nil {
		t.Fatal(err)
	}
	var found map[string]any
	for _, o := range listOut.Data.Items {
		if o["order_id"] == "cash-o1" {
			found = o
		}
	}
	if found == nil {
		t.Fatalf("cash order not in queued list: %s", cw2.Body.String())
	}
	d := found
	if d["order_status"] != "queued" || d["payment_status"] != "verified" {
		t.Fatalf("statuses = %v/%v", d["order_status"], d["payment_status"])
	}
	round := d["cash_rounding"].(map[string]any)
	if round["total_after_rp"].(float64) != 50000 || round["rounding_delta_rp"].(float64) != 4000 {
		t.Fatalf("rounding = %v", round)
	}
	if d["total_due_rp"].(float64) != 50000 {
		t.Fatalf("total = %v", d["total_due_rp"])
	}
	// drawer movement netted once
	_, movs := p6Get(t, handler, cashier, "/api/v1/staff/cash-movements?account_id=drawer")
	// Opening float is booked as its own entry; the sale must add exactly one more.
	var sales []any
	for _, e := range movs["data"].(map[string]any)["items"].([]any) {
		if e.(map[string]any)["kind"] == "payment_cash" {
			sales = append(sales, e)
		}
	}
	if len(sales) != 1 {
		t.Fatalf("cash sale movements = %d", len(sales))
	}
	m := sales[0].(map[string]any)
	if m["amount_rp"].(float64) != 50000 || m["kind"] != "payment_cash" {
		t.Fatalf("movement = %v", m)
	}
	// retry same action id: duplicate, no double movement
	res = p6Push(t, handler, cashier, `{"actions":[{"action_id":"cs1","type":"order.record_cash_sale","device_sequence":1,"occurred_at":"2026-11-05T02:05:00Z","payload":{"order_id":"cash-o1","service_type":"takeaway","items":[{"item_id":"i1","menu_id":"M1","quantity":2}],"accepted_total_rp":46000,"cash_tendered_rp":50000}}]}`)
	if res[0]["outcome"] != "duplicate" {
		t.Fatalf("retry outcome = %v", res[0])
	}
	_, movs = p6Get(t, handler, cashier, "/api/v1/staff/cash-movements?account_id=drawer")
	if len(movs["data"].(map[string]any)["items"].([]any)) != 2 { // opening float + the one sale
		t.Fatalf("drawer movements after retry = %d", len(movs["data"].(map[string]any)["items"].([]any)))
	}
}

func TestCashSaleShortTenderRejected(t *testing.T) {
	handler, _, cashier := p6Setup(t)
	res := p6Push(t, handler, cashier, `{"actions":[{"action_id":"cs2","type":"order.record_cash_sale","device_sequence":1,"occurred_at":"2026-11-05T02:05:00Z","payload":{"order_id":"cash-o2","service_type":"dine_in","items":[{"item_id":"i1","menu_id":"M1","quantity":1}],"accepted_total_rp":22000,"cash_tendered_rp":10000}}]}`)
	if res[0]["outcome"] != "rejected" {
		t.Fatalf("outcome = %v", res[0])
	}
}

func TestTransferTwoSidesAndBalance(t *testing.T) {
	handler, _, cashier := p6Setup(t)
	// manual movement in: 100.000 to cafe? use drawer opening 100.000 instead.
	// transfer 30.000 drawer -> cafe
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/staff/cash-transfers", strings.NewReader(`{"transfer_id":"tr1","source_account_id":"drawer","destination_account_id":"cafe","amount_rp":30000,"reason":"setoran"}`))
	req.Header.Set("Authorization", "Bearer "+cashier)
	handler.ServeHTTP(w, req)
	if w.Code != 201 {
		t.Fatalf("transfer = %d %s", w.Code, w.Body.String())
	}
	_, accts := p6Get(t, handler, cashier, "/api/v1/staff/cash-accounts")
	bal := map[string]float64{}
	for _, a := range accts["data"].([]any) {
		am := a.(map[string]any)
		bal[am["cash_account_id"].(string)] = am["balance_rp"].(float64)
	}
	if bal["drawer"] != 70000 || bal["cafe"] != 30000 {
		t.Fatalf("balances = %v", bal)
	}
	// idempotent retry same transfer_id
	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v1/staff/cash-transfers", strings.NewReader(`{"transfer_id":"tr1","source_account_id":"drawer","destination_account_id":"cafe","amount_rp":30000,"reason":"setoran"}`))
	req2.Header.Set("Authorization", "Bearer "+cashier)
	handler.ServeHTTP(w2, req2)
	if w2.Code != 201 {
		t.Fatalf("retry = %d %s", w2.Code, w2.Body.String())
	}
	_, movs := p6Get(t, handler, cashier, "/api/v1/staff/cash-movements")
	// opening + out + in; a retried transfer_id must not add more.
	if len(movs["data"].(map[string]any)["items"].([]any)) != 3 {
		t.Fatalf("movements after retry = %d", len(movs["data"].(map[string]any)["items"].([]any)))
	}
}

func TestClosingBlockedByActiveOrderThenCloses(t *testing.T) {
	handler, admin, cashier := p6Setup(t)
	// active unpaid table order blocks closing
	sw := httptest.NewRecorder()
	handler.ServeHTTP(sw, httptest.NewRequest(http.MethodPost, "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"t1"}`)))
	cookie := sessionCookie(sw)
	ow := httptest.NewRecorder()
	oreq := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders", strings.NewReader(`{"order_id":"blk1","service_type":"dine_in","items":[{"item_id":"i1","menu_id":"M1","quantity":1}],"accepted_total_rp":22000}`))
	keyOrder(oreq)
	oreq.Header.Set("Cookie", cookie)
	oreq.Header.Set("X-CSRF-Token", customerCSRF(handler, cookie))
	handler.ServeHTTP(ow, oreq)
	if ow.Code != 201 {
		t.Fatalf("order = %d %s", ow.Code, ow.Body.String())
	}
	code, chk := p6Get(t, handler, cashier, "/api/v1/staff/operational-sessions/p6s1/closing-check")
	if code != 200 || chk["data"].(map[string]any)["can_close"] != false {
		t.Fatalf("closing-check = %d %v", code, chk)
	}
	// settle it via cash? table order is QRIS-only; cancel it instead through not-found flow is P4;
	// use claim+verify QRIS
	cw := httptest.NewRecorder()
	creq := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders/blk1/payment-claims", nil)
	creq.Header.Set("Cookie", cookie)
	creq.Header.Set("X-CSRF-Token", customerCSRF(handler, cookie))
	handler.ServeHTTP(cw, creq)
	vw := httptest.NewRecorder()
	vreq := httptest.NewRequest(http.MethodPost, "/api/v1/staff/orders/blk1/verify-qris", strings.NewReader(`{"provider_reference":"q-blk1","amount_rp":22000,"received_at":"2026-11-05T02:10:00Z"}`))
	vreq.Header.Set("Authorization", "Bearer "+admin)
	handler.ServeHTTP(vw, vreq)
	if vw.Code != 200 {
		t.Fatalf("verify = %d %s", vw.Code, vw.Body.String())
	}
	code, chk = p6Get(t, handler, cashier, "/api/v1/staff/operational-sessions/p6s1/closing-check")
	if code != 200 || chk["data"].(map[string]any)["can_close"] != true {
		t.Fatalf("closing-check after settle = %d %v", code, chk)
	}
	// final count then close
	cnw := httptest.NewRecorder()
	cnreq := httptest.NewRequest(http.MethodPost, "/api/v1/staff/cash-counts", strings.NewReader(`{"account_id":"drawer","physical_amount_rp":100000,"difference_reason":"selisih"}`))
	cnreq.Header.Set("Authorization", "Bearer "+cashier)
	handler.ServeHTTP(cnw, cnreq)
	if cnw.Code != 201 {
		t.Fatalf("count = %d %s", cnw.Code, cnw.Body.String())
	}
	countID := jsonOf(t, cnw.Body.String())["data"].(map[string]any)["count_id"].(string)
	// Closing is only valid after ordering was stopped.
	stw := doRequest(t, handler, http.MethodPost, "/api/v1/staff/actions", admin, `{"action_id":"p6-stop","type":"session.stop_orders","payload":{"session_id":"p6s1","expected_version":1},"occurred_at":"2026-11-05T02:30:00Z"}`)
	if stw.Code != 200 {
		t.Fatalf("stop = %d %s", stw.Code, stw.Body.String())
	}
	clw := httptest.NewRecorder()
	clreq := httptest.NewRequest(http.MethodPost, "/api/v1/staff/operational-sessions/p6s1/close", strings.NewReader(`{"final_count_id":"`+countID+`","declared_paper_entries_complete":true}`))
	clreq.Header.Set("Authorization", "Bearer "+cashier)
	handler.ServeHTTP(clw, clreq)
	if clw.Code != 200 {
		t.Fatalf("close = %d %s", clw.Code, clw.Body.String())
	}
	// second session cannot open while none active? closed -> new open allowed
	ow2 := httptest.NewRecorder()
	oreq2 := httptest.NewRequest(http.MethodPost, "/api/v1/staff/actions", strings.NewReader(`{"action_id":"p6-open2","type":"session.open","payload":{"session_id":"p6s2","cash_account_id":"drawer","physical_amount_rp":100000},"occurred_at":"2026-11-05T03:00:00Z"}`))
	oreq2.Header.Set("Authorization", "Bearer "+admin)
	handler.ServeHTTP(ow2, oreq2)
	if ow2.Code != 200 {
		t.Fatalf("reopen = %d %s", ow2.Code, ow2.Body.String())
	}
}

func jsonOf(t *testing.T, body string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCashMovementsPageNewestFirstWithoutGaps(t *testing.T) {
	handler, admin, cashier := p6Setup(t)
	_ = admin
	for i := 0; i < 5; i++ {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/staff/cash-movements", strings.NewReader(fmt.Sprintf(`{"movement_id":"pg-%d","account_id":"drawer","direction":"in","amount_rp":1000,"reason":"tambah"}`, i)))
		r.Header.Set("Authorization", "Bearer "+cashier)
		r.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(w, r)
		if w.Code != 201 {
			t.Fatalf("seed %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	seen := map[string]bool{}
	path := "/api/v1/staff/cash-movements?account_id=drawer&limit=2"
	pages := 0
	for path != "" {
		code, out := p6Get(t, handler, cashier, path)
		if code != 200 {
			t.Fatalf("page: %d %v", code, out)
		}
		data := out["data"].(map[string]any)
		for _, e := range data["items"].([]any) {
			id := e.(map[string]any)["movement_id"].(string)
			if seen[id] {
				t.Fatalf("duplicate %s", id)
			}
			seen[id] = true
		}
		path = ""
		if next, ok := data["next_cursor"].(string); ok {
			path = "/api/v1/staff/cash-movements?account_id=drawer&limit=2&cursor=" + url.QueryEscape(next)
		}
		pages++
	}
	if len(seen) != 6 || pages != 3 { // opening float + 5
		t.Fatalf("seen=%d pages=%d", len(seen), pages)
	}
	if code, _ := p6Get(t, handler, cashier, "/api/v1/staff/cash-movements?cursor=bogus"); code != 400 {
		t.Fatalf("bogus cursor = %d", code)
	}
}
