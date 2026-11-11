package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// newCustomerFixture returns the router plus an admin token: the catalog and
// table setup these tests need is admin-only.
func newCustomerFixture(t *testing.T) (http.Handler, string) {
	t.Helper()
	handler, _ := newTestAPI(t)
	return handler, loginAs(t, handler, "admin")
}

func staffAction(t *testing.T, h http.Handler, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doRequest(t, h, http.MethodPost, "/api/v1/staff/actions", token, body)
}

func TestCustomerOrderAndVerifyE2E(t *testing.T) {
	h, token := newCustomerFixture(t)
	for _, body := range []string{
		`{"action_id":"t1","type":"table.upsert","payload":{"table_id":"T1","name":"Meja 1","code":"TOKEN1","active":true},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"c1","type":"catalog.upsert_category","payload":{"category_id":"C1","name":"Kopi","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"w1","type":"catalog.upsert_work_group","payload":{"group_id":"WG1","name":"Bar","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"g1","type":"catalog.upsert_option_group","payload":{"group_id":"G1","name":"Ukuran","min":0,"max":1,"active":true,"options":[{"option_id":"O1","name":"Large","price_rp":5000}],"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"m1","type":"catalog.upsert_menu","payload":{"menu_id":"M1","category_id":"C1","work_group_id":"WG1","name":"Es Kopi Susu","price_rp":22000,"active":true,"available":true,"option_group_ids":["G1"],"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"op","type":"session.open","payload":{"session_id":"S1","cash_account_id":"drawer","physical_amount_rp":100000},"occurred_at":"2026-11-04T00:00:00Z"}`,
	} {
		if w := staffAction(t, h, token, body); w.Code != 200 {
			t.Fatalf("action failed: %d %s", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	if w.Code != 200 {
		t.Fatalf("session failed: %d %s", w.Code, w.Body.String())
	}
	var sess struct {
		Data struct {
			SessionID string `json:"session_id"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &sess)
	cookie := sessionCookie(w)
	post := func(path, body string, staff bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		keyOrder(r)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Cookie", cookie)
		r.Header.Set("X-CSRF-Token", customerCSRF(h, cookie))
		if staff {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	orderBody := `{"order_id":"ord-1","service_type":"dine_in","accepted_total_rp":27000,"items":[{"item_id":"i1","menu_id":"M1","quantity":1,"notes":"","option_ids":["O1"]}]}`
	w = post("/api/v1/customer/orders", orderBody, false)
	if w.Code != 201 {
		t.Fatalf("create order: %d %s", w.Code, w.Body.String())
	}
	w = post("/api/v1/customer/orders", orderBody, false)
	if w.Code != 200 { // a retry is not a second creation
		t.Fatalf("idempotent replay: %d %s", w.Code, w.Body.String())
	}
	w = post("/api/v1/customer/orders", `{"order_id":"ord-2","service_type":"dine_in","accepted_total_rp":22000,"items":[{"item_id":"i2","menu_id":"M1","quantity":1}]}`, false)
	if w.Code != 409 {
		t.Fatalf("active unpaid: %d %s", w.Code, w.Body.String())
	}
	w = post("/api/v1/customer/orders/ord-1/payment-claims", "", false)
	if w.Code != 200 {
		t.Fatalf("claim: %d %s", w.Code, w.Body.String())
	}
	w = post("/api/v1/staff/orders/ord-1/verify-qris", `{"provider_reference":"QRIS-001","amount_rp":27000}`, true)
	if w.Code != 200 {
		t.Fatalf("verify: %d %s", w.Code, w.Body.String())
	}
	var result struct {
		Data struct {
			Order struct {
				QueueNumber int64  `json:"queue_number"`
				Status      string `json:"order_status"`
			} `json:"order"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	if result.Data.Order.QueueNumber != 1 || result.Data.Order.Status != "queued" {
		t.Fatalf("queue=%d status=%s", result.Data.Order.QueueNumber, result.Data.Order.Status)
	}
	w = post("/api/v1/staff/orders/ord-1/verify-qris", `{"provider_reference":"QRIS-001","amount_rp":27000}`, true)
	if w.Code != 409 {
		t.Fatalf("double verify: %d", w.Code)
	}
	w = post("/api/v1/staff/orders/ord-x/verify-qris", `{"provider_reference":"QRIS-002","amount_rp":1000}`, true)
	if w.Code != 404 {
		t.Fatalf("unknown order: %d", w.Code)
	}
	// verification by order code (kasir types P-xxxx), not only UUID
	w = post("/api/v1/customer/orders", `{"order_id":"ord-code","service_type":"dine_in","accepted_total_rp":27000,"items":[{"item_id":"i9","menu_id":"M1","quantity":1,"notes":"","option_ids":["O1"]}]}`, false)
	var created struct {
		Data struct {
			Code string `json:"order_code"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &created)
	if w.Code != 201 {
		t.Fatalf("order2: %d %s", w.Code, w.Body.String())
	}
	w = post("/api/v1/customer/orders/ord-code/payment-claims", "", false)
	if w.Code != 200 {
		t.Fatalf("claim2: %d %s", w.Code, w.Body.String())
	}
	w = post("/api/v1/staff/orders/"+created.Data.Code+"/verify-qris", `{"provider_reference":"QRIS-CODE","amount_rp":27000}`, true)
	if w.Code != 200 {
		t.Fatalf("verify by code: %d %s", w.Code, w.Body.String())
	}
}

func TestTakeawayFeeAndPartialThenFull(t *testing.T) {
	h, token := newCustomerFixture(t)
	for _, body := range []string{
		`{"action_id":"t1","type":"table.upsert","payload":{"table_id":"T1","name":"Meja 1","code":"TOKEN1","active":true},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"c1","type":"catalog.upsert_category","payload":{"category_id":"C1","name":"Kopi","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"w1","type":"catalog.upsert_work_group","payload":{"group_id":"WG1","name":"Bar","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"m1","type":"catalog.upsert_menu","payload":{"menu_id":"M1","category_id":"C1","work_group_id":"WG1","name":"Americano","price_rp":20000,"active":true,"available":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"op","type":"session.open","payload":{"session_id":"S1","cash_account_id":"drawer","physical_amount_rp":100000},"occurred_at":"2026-11-04T00:00:00Z"}`,
	} {
		if w := staffAction(t, h, token, body); w.Code != 200 {
			t.Fatalf("setup action: %d %s", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	var sess struct {
		Data struct {
			SessionID string `json:"session_id"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &sess)
	cookie := sessionCookie(w)
	post := func(path, body string, staff bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		keyOrder(r)
		r.Header.Set("Cookie", cookie)
		r.Header.Set("X-CSRF-Token", customerCSRF(h, cookie))
		if staff {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w = post("/api/v1/customer/orders", `{"order_id":"ord-t","service_type":"takeaway","accepted_total_rp":22000,"items":[{"item_id":"i1","menu_id":"M1","quantity":1}]}`, false)
	if w.Code != 201 {
		t.Fatalf("takeaway order: %d %s", w.Code, w.Body.String())
	}
	w = post("/api/v1/customer/orders/ord-t/payment-claims", "", false)
	if w.Code != 200 {
		t.Fatalf("claim: %d", w.Code)
	}
	w = post("/api/v1/staff/orders/ord-t/verify-qris", `{"provider_reference":"QRIS-A","amount_rp":10000}`, true)
	var p1 struct {
		Data struct {
			Order struct {
				Payment        string `json:"payment_status"`
				RemainingDueRp int64  `json:"remaining_due_rp"`
				QueueNumber    int64  `json:"queue_number"`
			} `json:"order"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &p1)
	if w.Code != 200 || p1.Data.Order.Payment != "partial" || p1.Data.Order.RemainingDueRp != 12000 || p1.Data.Order.QueueNumber != 0 {
		t.Fatalf("partial: %d %s", w.Code, w.Body.String())
	}
	w = post("/api/v1/staff/orders/ord-t/verify-qris", `{"provider_reference":"QRIS-B","amount_rp":12000}`, true)
	var p2 struct {
		Data struct {
			Order struct {
				Payment     string `json:"payment_status"`
				QueueNumber int64  `json:"queue_number"`
			} `json:"order"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &p2)
	if w.Code != 200 || p2.Data.Order.Payment != "verified" || p2.Data.Order.QueueNumber != 1 {
		t.Fatalf("full: %d %s", w.Code, w.Body.String())
	}
}

func TestRepriceAndClosed(t *testing.T) {
	h, token := newCustomerFixture(t)
	for _, body := range []string{
		`{"action_id":"t1","type":"table.upsert","payload":{"table_id":"T1","name":"Meja 1","code":"TOKEN1","active":true},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"c1","type":"catalog.upsert_category","payload":{"category_id":"C1","name":"Kopi","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"w1","type":"catalog.upsert_work_group","payload":{"group_id":"WG1","name":"Bar","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"m1","type":"catalog.upsert_menu","payload":{"menu_id":"M1","category_id":"C1","work_group_id":"WG1","name":"Americano","price_rp":20000,"active":true,"available":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"op","type":"session.open","payload":{"session_id":"S1","cash_account_id":"drawer","physical_amount_rp":100000},"occurred_at":"2026-11-04T00:00:00Z"}`,
	} {
		if w := staffAction(t, h, token, body); w.Code != 200 {
			t.Fatalf("setup: %d %s", w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	var sess struct {
		Data struct {
			SessionID string `json:"session_id"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &sess)
	cookie := sessionCookie(w)
	r := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders", strings.NewReader(`{"order_id":"ord-r","service_type":"dine_in","accepted_total_rp":999999,"items":[{"item_id":"i1","menu_id":"M1","quantity":1}]}`))
	keyOrder(r)
	r.Header.Set("Cookie", cookie)
	r.Header.Set("X-CSRF-Token", customerCSRF(h, cookie))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var p struct {
		Code string `json:"code"`
	}
	json.Unmarshal(w.Body.Bytes(), &p)
	if w.Code != 409 || p.Code != "REPRICE_REQUIRED" {
		t.Fatalf("reprice: %d %s", w.Code, w.Body.String())
	}
	if w2 := staffAction(t, h, token, `{"action_id":"stop","type":"session.stop_orders","payload":{"session_id":"S1","expected_version":1},"occurred_at":"2026-11-04T00:00:00Z"}`); w2.Code != 200 {
		t.Fatalf("stop orders: %d %s", w2.Code, w2.Body.String())
	}
	r = httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders", strings.NewReader(`{"order_id":"ord-r2","service_type":"dine_in","accepted_total_rp":20000,"items":[{"item_id":"i1","menu_id":"M1","quantity":1}]}`))
	keyOrder(r)
	r.Header.Set("Cookie", cookie)
	r.Header.Set("X-CSRF-Token", customerCSRF(h, cookie))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 409 {
		t.Fatalf("closed: %d %s", w.Code, w.Body.String())
	}
}

// Sebelum opening atau sesudah closing pelanggan harus tetap bisa membaca status tutup (FR79), bukan 500.
func TestServiceStatusWhenNoOpenSession(t *testing.T) {
	h, _ := newCustomerFixture(t)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/customer/service-status", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ordering_open":false`) {
		t.Fatalf("status tutup tidak terbaca: %d %s", w.Code, w.Body.String())
	}
}
