package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// p4Fixture returns the router with a cashier and an admin token.
func p4Fixture(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	handler, admin, cashier := newTestAPILoggedIn(t)
	return handler, cashier, admin
}

func p4CreateSessionAndOrder(t *testing.T, h http.Handler, orderID string, total int64) string {
	t.Helper()
	w := doRequest(t, h, http.MethodPost, "/api/v1/customer/sessions", "", `{"table_id":"T1"}`)
	var sess struct {
		Data struct {
			SessionID string `json:"session_id"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &sess); err != nil || sess.Data.SessionID == "" {
		t.Fatalf("session: %d %s", w.Code, w.Body.String())
	}
	cookie := sessionCookie(w)
	body := `{"order_id":"` + orderID + `","service_type":"takeaway","accepted_total_rp":` + itoa(total) + `,"items":[{"item_id":"i1","menu_id":"M1","quantity":1}]}`
	r := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders", strings.NewReader(body))
	keyOrder(r)
	r.Header.Set("Cookie", cookie)
	r.Header.Set("X-CSRF-Token", customerCSRF(h, cookie))
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 201 {
		t.Fatalf("order %s: %d %s", orderID, w.Code, w.Body.String())
	}
	return cookie
}

func itoa(n int64) string {
	return fmt.Sprintf("%d", n)
}

func p4SetupCatalog(t *testing.T, h http.Handler, adminToken string) {
	for _, body := range []string{
		`{"action_id":"t1","type":"table.upsert","payload":{"table_id":"T1","name":"Meja 1","code":"TOKEN1","active":true},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"w1","type":"catalog.upsert_work_group","payload":{"group_id":"WG1","name":"Bar","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"c1","type":"catalog.upsert_category","payload":{"category_id":"C1","name":"Kopi","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"m1","type":"catalog.upsert_menu","payload":{"menu_id":"M1","category_id":"C1","work_group_id":"WG1","name":"Americano","price_rp":20000,"active":true,"available":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"op","type":"session.open","payload":{"session_id":"S1","cash_account_id":"drawer","physical_amount_rp":100000},"occurred_at":"2026-11-04T00:00:00Z"}`,
	} {
		if w := staffAction(t, h, adminToken, body); w.Code != 200 {
			t.Fatalf("setup: %d %s", w.Code, w.Body.String())
		}
	}
}

func TestNotFoundCancelThenLatePayment(t *testing.T) {
	h, kasir, admin := p4Fixture(t)
	p4SetupCatalog(t, h, admin)
	cookie := p4CreateSessionAndOrder(t, h, "ord-nf", 22000)
	post := func(path, body, token, ck string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		keyOrder(r)
		r.Header.Set("Cookie", ck)
		r.Header.Set("X-CSRF-Token", customerCSRF(h, ck))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := post("/api/v1/customer/orders/ord-nf/payment-claims", "", "", cookie); w.Code != 200 {
		t.Fatalf("claim: %d", w.Code)
	}
	if w := post("/api/v1/staff/orders/ord-nf/mark-not-found", "", kasir, ""); w.Code != 200 {
		t.Fatalf("mark: %d %s", w.Code, w.Body.String())
	}
	if w := post("/api/v1/customer/orders", `{"order_id":"ord-nf2","service_type":"takeaway","accepted_total_rp":22000,"items":[{"item_id":"i1","menu_id":"M1","quantity":1}]}`, "", cookie); w.Code != 201 {
		t.Fatalf("new order after not_found should pass: %d %s", w.Code, w.Body.String())
	}
	if w := post("/api/v1/staff/orders/ord-nf/cancel-not-found", `{"reason":"pelanggan tidak bisa tunjukkan bukti"}`, kasir, ""); w.Code != 200 {
		t.Fatalf("cancel: %d %s", w.Code, w.Body.String())
	}
	if w := post("/api/v1/staff/orders/ord-nf/late-payment", `{"provider_reference":"LATE-1","amount_rp":22000}`, kasir, ""); w.Code != 200 {
		t.Fatalf("late: %d %s", w.Code, w.Body.String())
	}
	var res struct {
		Data struct {
			Order struct {
				Status      string `json:"order_status"`
				QueueNumber int64  `json:"queue_number"`
				AccessUntil string `json:"access_until"`
			} `json:"order"`
		}
	}
	json.Unmarshal(post("/api/v1/staff/orders/ord-nf/late-payment", `{"provider_reference":"LATE-2","amount_rp":0}`, kasir, "").Body.Bytes(), &res)
	r := httptest.NewRequest(http.MethodGet, "/api/v1/customer/orders/ord-nf", nil)
	r.Header.Set("Cookie", cookie)
	r.Header.Set("X-CSRF-Token", customerCSRF(h, cookie))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var ord struct {
		Data struct {
			Status string `json:"order_status"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &ord)
	// Spec: an expired/not-found payment never queues the order; the cashier
	// handles it as a refund, so the order stays cancelled.
	if ord.Data.Status != "cancelled" {
		t.Fatalf("late payment must not queue order, got %s (%s)", ord.Data.Status, w.Body.String())
	}
}

func TestCorrectionAdminOnly(t *testing.T) {
	h, kasir, admin := p4Fixture(t)
	p4SetupCatalog(t, h, admin)
	cookie := p4CreateSessionAndOrder(t, h, "ord-cor", 22000)
	post := func(path, body, token, ck string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		keyOrder(r)
		r.Header.Set("Cookie", ck)
		r.Header.Set("X-CSRF-Token", customerCSRF(h, ck))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	post("/api/v1/customer/orders/ord-cor/payment-claims", "", "", cookie)
	post("/api/v1/staff/orders/ord-cor/verify-qris", `{"provider_reference":"V-1","amount_rp":22000}`, kasir, "")
	if w := post("/api/v1/staff/orders/ord-cor/corrections", `{"reason":"item habis","kind":"item_replacement_cheaper","amount_rp":5000}`, kasir, ""); w.Code != 403 {
		t.Fatalf("kasir correction should 403: %d", w.Code)
	}
	if w := post("/api/v1/staff/orders/ord-cor/corrections", `{"reason":"item habis","kind":"item_replacement_cheaper","amount_rp":5000}`, admin, ""); w.Code != 201 {
		t.Fatalf("admin correction: %d %s", w.Code, w.Body.String())
	}
	w := httptest.NewRequest(http.MethodGet, "/api/v1/staff/orders/ord-cor/refunds", nil)
	w.Header.Set("Authorization", "Bearer "+admin)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, w)
	if !strings.Contains(rec.Body.String(), `"pending_return"`) {
		t.Fatalf("refund from correction missing: %s", rec.Body.String())
	}
}

func TestDoublePaymentLinkAndRefundComplete(t *testing.T) {
	h, kasir, admin := p4Fixture(t)
	p4SetupCatalog(t, h, admin)
	cookie := p4CreateSessionAndOrder(t, h, "ord-dbl", 22000)
	post := func(path, body, token, ck string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		keyOrder(r)
		r.Header.Set("Cookie", ck)
		r.Header.Set("X-CSRF-Token", customerCSRF(h, ck))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	post("/api/v1/customer/orders/ord-dbl/payment-claims", "", "", cookie)
	post("/api/v1/staff/orders/ord-dbl/verify-qris", `{"provider_reference":"D-1","amount_rp":22000}`, kasir, "")
	w := post("/api/v1/staff/orders/ord-dbl/link-double-payment", `{"provider_reference":"D-2","amount_rp":22000}`, kasir, "")
	if w.Code != 200 {
		t.Fatalf("link double: %d %s", w.Code, w.Body.String())
	}
	var linked struct {
		Data struct {
			Refunds []struct {
				ID     string `json:"refund_id"`
				Status string `json:"status"`
			} `json:"refunds"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &linked)
	if len(linked.Data.Refunds) == 0 {
		t.Fatal("double payment should create refund")
	}
	rid := linked.Data.Refunds[0].ID
	w2 := post("/api/v1/staff/refunds/"+rid+"/complete", `{"method":"cash","cash_account_id":"drawer"}`, kasir, "")
	if w2.Code != 200 {
		t.Fatalf("complete refund: %d %s", w2.Code, w2.Body.String())
	}
	if !strings.Contains(w2.Body.String(), `"done"`) {
		t.Fatalf("refund not done: %s", w2.Body.String())
	}
}

func TestConcurrentCorrectionsNeverRefundMoreThanPaid(t *testing.T) {
	h, kasir, admin := p4Fixture(t)
	p4SetupCatalog(t, h, admin)
	cookie := p4CreateSessionAndOrder(t, h, "ord-cum", 22000)
	post := func(path, body, token, ck string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		keyOrder(r)
		r.Header.Set("Cookie", ck)
		r.Header.Set("X-CSRF-Token", customerCSRF(h, ck))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	post("/api/v1/customer/orders/ord-cum/payment-claims", "", "", cookie)
	post("/api/v1/staff/orders/ord-cum/verify-qris", `{"provider_reference":"CUM-1","amount_rp":22000}`, kasir, "")
	const body = `{"reason":"item habis","kind":"item_replacement_cheaper","amount_rp":5000}`
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		go func() { codes <- post("/api/v1/staff/orders/ord-cum/corrections", body, admin, "").Code }()
	}
	created, conflict := 0, 0
	for i := 0; i < 8; i++ {
		switch c := <-codes; c {
		case 201:
			created++
		case 409:
			conflict++
		default:
			t.Fatalf("unexpected status %d", c)
		}
	}
	// 22000 paid: four refunds of 5000 fit, the rest must be refused.
	if created != 4 || conflict != 4 {
		t.Fatalf("created=%d conflict=%d", created, conflict)
	}
}
