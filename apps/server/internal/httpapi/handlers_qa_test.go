package httpapi

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
	"golang.org/x/crypto/bcrypt"
	"io"
	"log/slog"
)

// QA gate T080: uji uang/status/konkurensi/keamanan sesuai kriteria tasks.md.
// Skenario: referensi QRIS ganda, verifikasi bersamaan, refund kumulatif,
// closing vs transaksi, revoked account, akses pesanan asing.

func qaFixture(t *testing.T) (h http.Handler, admin, cashier string) {
	t.Helper()
	s := store.NewMemory()
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	for _, u := range []domain.StaffUser{
		{ID: "admin", Username: "admin", Role: domain.Admin, PasswordHash: string(hash), Active: true},
		{ID: "cashier", Username: "cashier", Role: domain.Cashier, PasswordHash: string(hash), Active: true},
	} {
		s.AddUser(t.Context(), u)
	}
	h = NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), s)
	admin = qaLogin(t, h, "admin", "secret")
	cashier = qaLogin(t, h, "cashier", "secret")
	for _, a := range []struct {
		id, typ string
		payload map[string]any
	}{
		{"t1", "table.upsert", map[string]any{"table_id": "T1", "name": "Meja 1", "code": "TOKEN1", "active": true}},
		{"c1", "catalog.upsert_category", map[string]any{"category_id": "C1", "name": "Kopi", "active": true, "version": 0}},
		{"w1", "catalog.upsert_work_group", map[string]any{"group_id": "WG1", "name": "Bar", "active": true, "version": 0}},
		{"m1", "catalog.upsert_menu", map[string]any{"menu_id": "M1", "category_id": "C1", "work_group_id": "WG1", "name": "Es Kopi Susu", "price_rp": 22000, "active": true, "available": true, "version": 0}},
		{"op", "session.open", map[string]any{"session_id": "qa-gate", "physical_amount_rp": 100000}},
	} {
		if code, body := qaAction(t, h, admin, a.typ, a.payload); code != 200 {
			t.Fatalf("seed %s: %d %s", a.typ, code, body)
		}
	}
	return
}

func qaLogin(t *testing.T, h http.Handler, user, pass string) string {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	req := httptest.NewRequest("POST", "/api/v1/staff/auth/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("login %s: %d %s", user, rec.Code, rec.Body.String())
	}
	var auth struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &auth)
	return auth.Data.Token
}

func qaAction(t *testing.T, h http.Handler, token, action string, payload any) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"action_id": qaID(), "type": action, "payload": payload, "occurred_at": time.Now().UTC().Format(time.RFC3339)})
	req := httptest.NewRequest("POST", "/api/v1/staff/actions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func qaCustomerOrder(t *testing.T, h http.Handler, amount int64, itemID string) (string, string) {
	t.Helper()
	// customer session + order
	req := httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 && rec.Code != 201 {
		t.Fatalf("customer session: %d %s", rec.Code, rec.Body.String())
	}
	customerCookies := cookiesOf(rec)
	body := map[string]any{
		"order_id":          fmt.Sprintf("ord-%s", qaID()),
		"service_type":      "dine_in",
		"accepted_total_rp": amount,
		"items":             []map[string]any{{"item_id": qaID(), "menu_id": itemID, "quantity": 1}},
	}
	raw, _ := json.Marshal(body)
	req = httptest.NewRequest("POST", "/api/v1/customer/orders", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", customerCookies)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 && rec.Code != 201 {
		t.Fatalf("customer order: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Data struct {
			OrderID string `json:"order_id"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &created)
	return created.Data.OrderID, customerCookies
}

func qaCustomerOrderAt(t *testing.T, h http.Handler, tableID string, amount int64, itemID string) (string, string) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"`+tableID+`"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 && rec.Code != 201 {
		t.Fatalf("customer session %s: %d %s", tableID, rec.Code, rec.Body.String())
	}
	cookie := cookiesOf(rec)
	body := map[string]any{
		"order_id":          qaID(),
		"service_type":      "dine_in",
		"accepted_total_rp": amount,
		"items":             []map[string]any{{"item_id": qaID(), "menu_id": itemID, "quantity": 1}},
	}
	raw, _ := json.Marshal(body)
	req = httptest.NewRequest("POST", "/api/v1/customer/orders", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Cookie", cookie)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 && rec.Code != 201 {
		t.Fatalf("customer order %s: %d %s", tableID, rec.Code, rec.Body.String())
	}
	var created struct {
		Data struct {
			OrderID string `json:"order_id"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &created)
	return created.Data.OrderID, cookie
}

func cookiesOf(rec *httptest.ResponseRecorder) string {
	var parts []string
	for _, c := range rec.Result().Cookies() {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

func qaClaim(t *testing.T, h http.Handler, cookie, orderID string) int {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/v1/customer/orders/"+orderID+"/payment-claims", nil)
	req.Header.Set("Cookie", cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func qaVerify(t *testing.T, h http.Handler, cookie, orderIDorCode, ref string, amount int64) (int, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"provider_reference": ref, "amount_rp": amount})
	req := httptest.NewRequest("POST", "/api/v1/staff/orders/"+orderIDorCode+"/verify-qris", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+cookie)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestQADoubleReferenceRejected(t *testing.T) {
	h, _, cashier := qaFixture(t)
	orderID, cust := qaCustomerOrder(t, h, qaPrice(t, h), qaMenuItem(t, h))
	if code := qaClaim(t, h, cust, orderID); code != 200 {
		t.Fatalf("claim: %d", code)
	}
	// verifikasi pertama sukses
	if code, body := qaVerify(t, h, cashier, orderID, "QRIS-DOUBLE-1", qaMenuPrice); code != 200 {
		t.Fatalf("verify 1: %d %s", code, body)
	}
	// referensi sama dipakai ulang di pesanan lain → harus ditolak
	order2, cust2 := qaCustomerOrder(t, h, qaPrice(t, h), qaMenuItem(t, h))
	qaClaim(t, h, cust2, order2)
	if code, body := qaVerify(t, h, cashier, order2, "QRIS-DOUBLE-1", qaMenuPrice); code == 200 {
		t.Fatalf("referensi ganda diterima: %s", body)
	}
}

func qaMenuItem(t *testing.T, h http.Handler) string {
	t.Helper()
	// dev seed has menu items; ambil lewat katalog publik
	req := httptest.NewRequest("GET", "/api/v1/customer/catalog", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var cat struct {
		Data struct {
			Items []struct {
				ID    string `json:"menu_id"`
				Price int64  `json:"price_rp"`
			} `json:"items"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &cat)
	if len(cat.Data.Items) == 0 {
		t.Fatal("katalog kosong")
	}
	qaMenuPrice = cat.Data.Items[0].Price
	return cat.Data.Items[0].ID
}

var qaMenuPrice int64

func qaPrice(t *testing.T, h http.Handler) int64 {
	t.Helper()
	qaMenuItem(t, h)
	return qaMenuPrice
}

func TestQAConcurrentVerifySingleQueue(t *testing.T) {
	h, _, cashier := qaFixture(t)
	orderID, cust := qaCustomerOrder(t, h, qaPrice(t, h), qaMenuItem(t, h))
	if code := qaClaim(t, h, cust, orderID); code != 200 {
		t.Fatalf("claim: %d", code)
	}
	var wg sync.WaitGroup
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body, _ := json.Marshal(map[string]any{"provider_reference": fmt.Sprintf("QRIS-C-%d", i), "amount_rp": qaMenuPrice})
			req := httptest.NewRequest("POST", "/api/v1/staff/orders/"+orderID+"/verify-qris", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+cashier)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			codes <- rec.Code
		}(i)
	}
	wg.Wait()
	close(codes)
	ok := 0
	for c := range codes {
		if c == 200 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("verifikasi bersamaan: sukses=%d, ingin tepat 1", ok)
	}
}

func TestQARefundFlowAndComplete(t *testing.T) {
	h, _, cashier := qaFixture(t)
	orderID, cust := qaCustomerOrder(t, h, qaPrice(t, h), qaMenuItem(t, h))
	if code := qaClaim(t, h, cust, orderID); code != 200 {
		t.Fatalf("claim: %d", code)
	}
	if code, body := qaVerify(t, h, cashier, orderID, "QRIS-RF1", qaMenuPrice); code != 200 {
		t.Fatalf("verify 1: %d %s", code, body)
	}
	// pembayaran ganda: uang masuk kedua dikaitkan, refund otomatis untuk kelebihan
	body, _ := json.Marshal(map[string]any{"provider_reference": "QRIS-RF2"})
	req := httptest.NewRequest("POST", "/api/v1/staff/orders/"+orderID+"/link-double-payment", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+cashier)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("link double: %d %s", rec.Code, rec.Body.String())
	}
	var linked struct {
		Data struct {
			Refunds []struct {
				ID     string `json:"refund_id"`
				Status string `json:"status"`
			} `json:"refunds"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &linked)
	if len(linked.Data.Refunds) == 0 {
		t.Fatal("double payment harus membuat refund")
	}
	// refund belum selesai otomatis: kasir menuntaskan manual
	rid := linked.Data.Refunds[0].ID
	body, _ = json.Marshal(map[string]any{"method": "tunai", "ref": "STRUK-QA"})
	req = httptest.NewRequest("POST", "/api/v1/staff/refunds/"+rid+"/complete", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+cashier)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("complete refund: %d %s", rec.Code, rec.Body.String())
	}
}

func TestQAClosingBlocksNewButKeepsRunning(t *testing.T) {
	h, admin, cashier := qaFixture(t)
	_ = admin
	orderID, cust := qaCustomerOrder(t, h, qaPrice(t, h), qaMenuItem(t, h))
	qaClaim(t, h, cust, orderID)
	// closing-check boleh 200 walau ada pesanan aktif (laporan), close harus 409
	req := httptest.NewRequest("GET", "/api/v1/staff/operational-sessions/qa-gate/closing-check", nil)
	req.Header.Set("Authorization", "Bearer "+cashier)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("closing-check: %d %s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest("POST", "/api/v1/staff/operational-sessions/qa-gate/close", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer "+admin)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 409 {
		t.Fatalf("close dengan pesanan aktif: %d %s (ingin 409)", rec.Code, rec.Body.String())
	}
}

func TestQARevokedAccountRejected(t *testing.T) {
	s := store.NewMemory()
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	s.AddUser(t.Context(), domain.StaffUser{ID: "cashier3", Username: "cashier3", Role: domain.Cashier, PasswordHash: string(hash), Active: true})
	h := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), s)
	token := qaLogin(t, h, "cashier3", "secret")
	// nonaktifkan akun langsung di store (jalur admin: user management via state)
	s.AddUser(t.Context(), domain.StaffUser{ID: "cashier3", Username: "cashier3", Role: domain.Cashier, PasswordHash: string(hash), Active: false})
	req := httptest.NewRequest("GET", "/api/v1/staff/cash-accounts", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("token akun nonaktif masih hidup: %d", rec.Code)
	}
	// login akun nonaktif ditolak
	if code := qaLoginExpect(t, h, "cashier3", "secret"); code == 200 {
		t.Fatal("login akun nonaktif diterima")
	}
}

func TestQAForeignOrderAccessDenied(t *testing.T) {
	h, _, _ := qaFixture(t)
	orderID, cust := qaCustomerOrder(t, h, qaPrice(t, h), qaMenuItem(t, h))
	// browser lain (tanpa cookie) tidak boleh membaca pesanan itu
	req := httptest.NewRequest("GET", "/api/v1/customer/orders/"+orderID, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 && rec.Code != 404 {
		t.Fatalf("akses pesanan asing: %d (ingin 401/404)", rec.Code)
	}
	// sesi lain (bukan pemilik) juga tidak boleh
	req2 := httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":""}`))
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	req3 := httptest.NewRequest("GET", "/api/v1/customer/orders/"+orderID, nil)
	for _, c := range rec2.Result().Cookies() {
		req3.AddCookie(c)
	}
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, req3)
	if rec3.Code != 403 && rec3.Code != 404 {
		t.Fatalf("akses lintas sesi: %d (ingin 403/404)", rec3.Code)
	}
	_ = cust
}

func TestQARateLimitFiveFails(t *testing.T) {
	h, _, _ := qaFixture(t)
	for i := 0; i < 5; i++ {
		qaLoginExpect(t, h, "cashier", "salah")
	}
	body, _ := json.Marshal(map[string]string{"username": "cashier", "password": "secret"})
	req := httptest.NewRequest("POST", "/api/v1/staff/auth/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 429 {
		t.Fatalf("login ke-6 benar harus 429, dapat %d", rec.Code)
	}
}

func qaLoginExpect(t *testing.T, h http.Handler, user, pass string) int {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
	req := httptest.NewRequest("POST", "/api/v1/staff/auth/login", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func TestQAClaimAfterPaidRejected(t *testing.T) {
	h, _, cashier := qaFixture(t)
	orderID, cust := qaCustomerOrder(t, h, qaPrice(t, h), qaMenuItem(t, h))
	if code := qaClaim(t, h, cust, orderID); code != 200 {
		t.Fatalf("claim: %d", code)
	}
	if code, body := qaVerify(t, h, cashier, orderID, "QRIS-W1", qaMenuPrice); code != 200 {
		t.Fatalf("verify setelah claim: %d %s", code, body)
	}
	if code := qaClaim(t, h, cust, orderID); code == 200 {
		t.Fatal("claim setelah lunas diterima")
	}
}

func qaID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return fmt.Sprintf("%x", b)
}
