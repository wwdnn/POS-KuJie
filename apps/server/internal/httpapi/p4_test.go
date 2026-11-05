package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func bcryptHash(s string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(s), bcrypt.MinCost)
	return string(b), err
}

func p4Fixture(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	s := store.NewMemory()
	hashStaff, _ := bcryptHash("secret")
	hashAdmin, _ := bcryptHash("secret")
	if err := s.AddUser(t.Context(), domain.StaffUser{ID: "c1", Username: "kasir", Role: domain.Cashier, PasswordHash: hashStaff, Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddUser(t.Context(), domain.StaffUser{ID: "a1", Username: "admin", Role: domain.Admin, PasswordHash: hashAdmin, Active: true}); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(discardLogger(), s)
	login := func(user string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/staff/auth/login", strings.NewReader(`{"username":"`+user+`","password":"secret"}`)))
		var a struct {
			Data struct {
				Token string `json:"token"`
			}
		}
		json.Unmarshal(w.Body.Bytes(), &a)
		return a.Data.Token
	}
	return h, login("kasir"), login("admin")
}

func p4SetupCatalog(t *testing.T, h http.Handler, adminToken string) {
	for _, body := range []string{
		`{"action_id":"w1","type":"catalog.upsert_work_group","payload":{"group_id":"WG1","name":"Bar","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"c1","type":"catalog.upsert_category","payload":{"category_id":"C1","name":"Kopi","active":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"m1","type":"catalog.upsert_menu","payload":{"menu_id":"M1","category_id":"C1","work_group_id":"WG1","name":"Americano","price_rp":20000,"active":true,"available":true,"version":0},"occurred_at":"2026-11-04T00:00:00Z"}`,
		`{"action_id":"op","type":"session.open","payload":{"session_id":"S1","physical_amount_rp":100000},"occurred_at":"2026-11-04T00:00:00Z"}`,
	} {
		if w := staffAction(t, h, adminToken, body); w.Code != 200 {
			t.Fatalf("setup: %d %s", w.Code, w.Body.String())
		}
	}
}

func p4CreateSessionAndOrder(t *testing.T, h http.Handler, orderID string, total int64) string {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/customer/sessions", strings.NewReader(`{}`)))
	var sess struct {
		Data struct {
			SessionID string `json:"session_id"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &sess)
	cookie := "customer_session=" + sess.Data.SessionID
	body := `{"order_id":"` + orderID + `","service_type":"takeaway","accepted_total_rp":` + itoa(total) + `,"items":[{"item_id":"i1","menu_id":"M1","quantity":1}]}`
	r := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders", strings.NewReader(body))
	r.Header.Set("Cookie", cookie)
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

func TestNotFoundCancelThenLatePayment(t *testing.T) {
	h, kasir, admin := p4Fixture(t)
	p4SetupCatalog(t, h, admin)
	cookie := p4CreateSessionAndOrder(t, h, "ord-nf", 22000)
	post := func(path, body, token, ck string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Cookie", ck)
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
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var ord struct {
		Data struct {
			Status string `json:"order_status"`
		}
	}
	json.Unmarshal(w.Body.Bytes(), &ord)
	if ord.Data.Status != "queued" {
		t.Fatalf("late payment should queue order, got %s (%s)", ord.Data.Status, w.Body.String())
	}
}

func TestCorrectionAdminOnly(t *testing.T) {
	h, kasir, admin := p4Fixture(t)
	p4SetupCatalog(t, h, admin)
	cookie := p4CreateSessionAndOrder(t, h, "ord-cor", 22000)
	post := func(path, body, token, ck string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Cookie", ck)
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
		r.Header.Set("Cookie", ck)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	post("/api/v1/customer/orders/ord-dbl/payment-claims", "", "", cookie)
	post("/api/v1/staff/orders/ord-dbl/verify-qris", `{"provider_reference":"D-1","amount_rp":22000}`, kasir, "")
	w := post("/api/v1/staff/orders/ord-dbl/link-double-payment", `{"provider_reference":"D-2"}`, kasir, "")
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
	w2 := post("/api/v1/staff/refunds/"+rid+"/complete", `{"method":"tunai","ref":"STRUK-9"}`, kasir, "")
	if w2.Code != 200 {
		t.Fatalf("complete refund: %d %s", w2.Code, w2.Body.String())
	}
	if !strings.Contains(w2.Body.String(), `"done"`) {
		t.Fatalf("refund not done: %s", w2.Body.String())
	}
}
