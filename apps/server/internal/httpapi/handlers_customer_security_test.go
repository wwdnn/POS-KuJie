package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// customerFixture boots the router and seeds the one table these tests scan.
func customerFixture(t *testing.T) http.Handler {
	t.Helper()
	handler, pool := newTestAPI(t)
	seedTable(t, pool, "T1")
	return handler
}

// customerCSRF fetches the token for an existing cookie the way a reloaded
// browser does, so tests exercise the guard instead of bypassing it.
func customerCSRF(h http.Handler, cookie string) string {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/customer/csrf-token", nil)
	r.Header.Set("Cookie", cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var body struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return body.Data.CSRFToken
}

type customerSession struct {
	id    string
	csrf  string
	setBy *http.Cookie
}

func openCustomerSession(t *testing.T, h http.Handler, tableID string) customerSession {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"`+tableID+`"}`))
	r.Header.Set("Origin", "http://example.test")
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("session failed: %d %s", w.Code, w.Body.String())
	}
	var body struct {
		Data struct {
			SessionID string `json:"session_id"`
			CSRFToken string `json:"csrf_token"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var cookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "customer_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("customer_session cookie missing")
	}
	return customerSession{id: body.Data.SessionID, csrf: body.Data.CSRFToken, setBy: cookie}
}

func TestCustomerSessionIsPerBrowserNotPerTable(t *testing.T) {
	h := customerFixture(t)
	first := openCustomerSession(t, h, "T1")
	second := openCustomerSession(t, h, "T1")
	if first.id == "" || first.id == second.id {
		t.Fatalf("same table must not share a session: %q %q", first.id, second.id)
	}
	if first.csrf == "" || first.csrf == second.csrf {
		t.Fatalf("csrf token must be per session: %q %q", first.csrf, second.csrf)
	}
}

func TestCustomerSessionCookieCarriesProtectiveAttributes(t *testing.T) {
	h := customerFixture(t)
	cookie := openCustomerSession(t, h, "T1").setBy
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/api/v1/customer" || cookie.MaxAge <= 0 {
		t.Fatalf("weak cookie: %+v", cookie)
	}
	if strings.Contains(cookie.Value, " ") || cookie.Value == "" {
		t.Fatalf("bad cookie value: %q", cookie.Value)
	}
}

func TestCustomerSessionCookieIsSecureOverTLS(t *testing.T) {
	h := customerFixture(t)
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "https://example.test/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`))
	h.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.Name == "customer_session" && !c.Secure {
			t.Fatal("cookie over TLS must be Secure")
		}
	}
}

func TestCustomerMutationRequiresCSRFTokenAndTrustedOrigin(t *testing.T) {
	h := customerFixture(t)
	session := openCustomerSession(t, h, "T1")
	mutate := func(apply func(*http.Request)) int {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders", strings.NewReader(`{"order_id":"o1"}`))
		keyOrder(r)
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(session.setBy)
		apply(r)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	if code := mutate(func(*http.Request) {}); code != 403 {
		t.Fatalf("missing csrf token must be rejected, got %d", code)
	}
	if code := mutate(func(r *http.Request) { r.Header.Set("X-CSRF-Token", "wrong") }); code != 403 {
		t.Fatalf("wrong csrf token must be rejected, got %d", code)
	}
	if code := mutate(func(r *http.Request) {
		r.Header.Set("X-CSRF-Token", session.csrf)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}); code != 403 {
		t.Fatalf("cross-site request must be rejected, got %d", code)
	}
	if code := mutate(func(r *http.Request) {
		r.Header.Set("X-CSRF-Token", session.csrf)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}); code == 403 {
		t.Fatal("same-origin request with valid csrf token must pass the guard")
	}
}

func TestCustomerReadDoesNotRequireCSRFToken(t *testing.T) {
	h := customerFixture(t)
	session := openCustomerSession(t, h, "T1")
	r := httptest.NewRequest(http.MethodGet, "/api/v1/customer/orders", nil)
	keyOrder(r)
	r.AddCookie(session.setBy)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("read must stay available: %d %s", w.Code, w.Body.String())
	}
}

// Web memakai ulang sesi yang masih hidup bila meja sama (FR38), jadi csrf-token melaporkan meja sesi.
func TestCSRFTokenReportsSessionTable(t *testing.T) {
	h := customerFixture(t)
	s := openCustomerSession(t, h, "T1")
	r := httptest.NewRequest(http.MethodGet, "/api/v1/customer/csrf-token", nil)
	r.Header.Set("Cookie", s.setBy.String())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"table_id":"T1"`) {
		t.Fatalf("table_id tidak dilaporkan: %s", w.Body.String())
	}
}
