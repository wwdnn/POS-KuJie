package test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

type custSession struct {
	id, csrf string
	cookie   *http.Cookie
}

func customerApp(t *testing.T) *fiber.App {
	t.Helper()
	app := newApp(t)
	seedTable(t, "T1")
	return app
}

func openCustomer(t *testing.T, app *fiber.App, body string, apply ...func(*http.Request)) (custSession, *http.Response) {
	t.Helper()
	res := request(t, app, "POST", "/api/v1/customer/sessions", "", body, apply...)
	defer res.Body.Close()
	var out struct {
		Data struct {
			SessionID string `json:"session_id"`
			CSRFToken string `json:"csrf_token"`
		}
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	s := custSession{id: out.Data.SessionID, csrf: out.Data.CSRFToken}
	for _, c := range res.Cookies() {
		if c.Name == "customer_session" {
			s.cookie = c
		}
	}
	return s, res
}

func openT1(t *testing.T, app *fiber.App) custSession {
	t.Helper()
	s, res := openCustomer(t, app, `{"table_id":"T1"}`)
	if res.StatusCode != 200 || s.cookie == nil {
		t.Fatalf("session failed: %d", res.StatusCode)
	}
	return s
}

func withCookie(s custSession, extra ...func(*http.Request)) []func(*http.Request) {
	return append([]func(*http.Request){func(r *http.Request) { r.AddCookie(s.cookie) }}, extra...)
}

func TestCustomerSessionIsPerBrowserNotPerTable(t *testing.T) {
	app := customerApp(t)
	first, second := openT1(t, app), openT1(t, app)
	if first.id == "" || first.id == second.id {
		t.Fatalf("same table must not share a session: %q %q", first.id, second.id)
	}
	if first.csrf == "" || first.csrf == second.csrf {
		t.Fatalf("csrf token must be per session: %q %q", first.csrf, second.csrf)
	}
}

func TestCustomerSessionCookieCarriesProtectiveAttributes(t *testing.T) {
	c := openT1(t, customerApp(t)).cookie
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/api/v1/customer" || c.MaxAge <= 0 {
		t.Fatalf("weak cookie: %+v", c)
	}
	if strings.Contains(c.Value, " ") || c.Value == "" {
		t.Fatalf("bad cookie value: %q", c.Value)
	}
}

func TestCustomerSessionCookieIsSecureOverTLS(t *testing.T) {
	app := customerApp(t)
	res := request(t, app, "POST", "/api/v1/customer/sessions", "", `{"table_id":"T1"}`,
		func(r *http.Request) { r.Header.Set("X-Forwarded-Proto", "https") })
	defer res.Body.Close()
	found := false
	for _, c := range res.Cookies() {
		if c.Name == "customer_session" {
			found = true
			if !c.Secure {
				t.Fatal("cookie over TLS must be Secure")
			}
		}
	}
	if !found {
		t.Fatal("no cookie")
	}
}

func TestCustomerSessionStoresOnlyTheTokenFingerprint(t *testing.T) {
	app := customerApp(t)
	s := openT1(t, app)
	if n := count(t, `select count(*) from customer_sessions where id=? and token_hash = convert_to(?, 'UTF8')`, s.id, s.cookie.Value); n != 0 {
		t.Fatal("token stored as is")
	}
	exec(t, `update customer_sessions set created_at = now() - interval '7 hours', expires_at = now() - interval '1 hour'`)
	res := request(t, app, "GET", "/api/v1/customer/csrf-token", "", "", withCookie(s)...)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("expired session alive: %d", res.StatusCode)
	}
}

func TestCustomerSessionRefusesUnknownTable(t *testing.T) {
	app := customerApp(t)
	if _, res := openCustomer(t, app, `{"table_id":"NOPE"}`); res.StatusCode != 404 {
		t.Fatalf("unknown table = %d", res.StatusCode)
	}
	if _, res := openCustomer(t, app, `{}`); res.StatusCode != 400 {
		t.Fatalf("no table = %d", res.StatusCode)
	}
}

func TestReserveSessionHasNoTable(t *testing.T) {
	app := customerApp(t)
	s, res := openCustomer(t, app, `{"entry":"reserve"}`)
	if res.StatusCode != 200 || s.cookie == nil {
		t.Fatalf("reserve = %d", res.StatusCode)
	}
	if n := count(t, `select count(*) from customer_sessions where id=? and table_id is null`, s.id); n != 1 {
		t.Fatal("reserve session must not carry a table")
	}
	if _, res := openCustomer(t, app, `{"entry":"reserve","table_id":"T1"}`); res.StatusCode != 400 {
		t.Fatalf("reserve with table = %d", res.StatusCode)
	}
}

// Middleware reused by later features: mutation needs CSRF token and a trusted origin.
func TestCustomerMutationRequiresCSRFTokenAndTrustedOrigin(t *testing.T) {
	app := customerApp(t)
	s := openT1(t, app)
	mutate := func(apply func(*http.Request)) int {
		res := request(t, app, "POST", "/api/v1/customer/orders", "", `{}`, withCookie(s, apply)...)
		res.Body.Close()
		return res.StatusCode
	}
	if code := mutate(func(*http.Request) {}); code != 403 {
		t.Fatalf("missing csrf token must be rejected, got %d", code)
	}
	if code := mutate(func(r *http.Request) { r.Header.Set("X-CSRF-Token", "wrong") }); code != 403 {
		t.Fatalf("wrong csrf token must be rejected, got %d", code)
	}

	if code := mutate(func(r *http.Request) {
		r.Header.Set("X-CSRF-Token", s.csrf)
		r.Header.Set("Sec-Fetch-Site", "cross-site")
	}); code != 403 {
		t.Fatalf("cross-site request must be rejected, got %d", code)
	}
	if code := mutate(func(r *http.Request) {
		r.Header.Set("X-CSRF-Token", s.csrf)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	}); code != 400 {
		t.Fatalf("same-origin request with valid csrf token must pass the guard (then fail the missing Idempotency-Key), got %d", code)
	}
	res := request(t, app, "POST", "/api/v1/customer/orders", "", `{}`)
	res.Body.Close()
	if res.StatusCode != 401 {
		t.Fatalf("no cookie = %d want 401", res.StatusCode)
	}
}

func TestCustomerReadDoesNotRequireCSRFToken(t *testing.T) {
	app := customerApp(t)
	res := request(t, app, "GET", "/api/v1/customer/orders", "", "", withCookie(openT1(t, app))...)
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("read must stay available: %d", res.StatusCode)
	}
}

// Web reuses a live session for the same table (FR38), so csrf-token reports the table.
func TestCSRFTokenReportsSessionTable(t *testing.T) {
	app := customerApp(t)
	s := openT1(t, app)
	res := request(t, app, "GET", "/api/v1/customer/csrf-token", "", "", withCookie(s)...)
	defer res.Body.Close()
	var out struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
			TableID   string `json:"table_id"`
		}
	}
	_ = json.NewDecoder(res.Body).Decode(&out)
	if out.Data.TableID != "T1" || out.Data.CSRFToken != s.csrf {
		t.Fatalf("csrf-token = %+v", out.Data)
	}
}
