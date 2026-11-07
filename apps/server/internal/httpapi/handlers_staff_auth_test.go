package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func staffLogin(t *testing.T, h http.Handler, username, password string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	w := doRequest(t, h, http.MethodPost, "/api/v1/staff/auth/login", "",
		`{"username":"`+username+`","password":"`+password+`"}`)
	var token string
	if w.Code == 200 {
		token = decodeToken(t, w.Body.Bytes())
	}
	return w, token
}

func staffMe(t *testing.T, h http.Handler, token string) int {
	t.Helper()
	return doRequest(t, h, http.MethodGet, "/api/v1/staff/me", token, "").Code
}

// A deactivated cashier must lose access immediately: the owner disables an
// account precisely because that person should stop touching money now.
func TestStaffTokenStopsWorkingAfterUserDeactivated(t *testing.T) {
	h, pool := newTestAPI(t)
	_, token := staffLogin(t, h, "cashier", testPassword)
	if token == "" {
		t.Fatal("login must return a token")
	}
	if code := staffMe(t, h, token); code != 200 {
		t.Fatalf("active user: got %d want 200", code)
	}
	deactivate(t, pool, "cashier")
	if code := staffMe(t, h, token); code != 401 {
		t.Fatalf("deactivated user: got %d want 401", code)
	}
}

// Logging out one tablet must not log out the cashier's other device, but
// disabling the account must end every session at once.
func TestRevokeUserEndsEverySessionWhileLogoutIsPerDevice(t *testing.T) {
	h, pool := newTestAPI(t)
	_, first := staffLogin(t, h, "cashier", testPassword)
	_, second := staffLogin(t, h, "cashier", testPassword)
	if first == second {
		t.Fatal("each login must mint its own token")
	}
	if w := doRequest(t, h, http.MethodPost, "/api/v1/staff/auth/logout", first, ""); w.Code != 200 {
		t.Fatalf("logout: %d %s", w.Code, w.Body.String())
	}
	if code := staffMe(t, h, first); code != 401 {
		t.Fatalf("logged out device: got %d want 401", code)
	}
	if code := staffMe(t, h, second); code != 200 {
		t.Fatalf("other device must stay logged in: got %d want 200", code)
	}
	deactivate(t, pool, "cashier")
	if code := staffMe(t, h, second); code != 401 {
		t.Fatalf("revoked user: got %d want 401", code)
	}
}

// Password guessing from one machine must be throttled even when the attacker
// rotates usernames, and the client must be told when to come back.
func TestLoginRateLimitPerClientReturnsRetryAfter(t *testing.T) {
	h, _ := newTestAPI(t)
	var last *httptest.ResponseRecorder
	for i := 0; i < 25; i++ {
		w, _ := staffLogin(t, h, "cashier", "salah")
		last = w
		if w.Code == 429 {
			break
		}
	}
	if last.Code != 429 {
		t.Fatalf("guessing must be throttled: got %d want 429", last.Code)
	}
	if last.Header().Get("Retry-After") == "" {
		t.Fatal("429 must carry Retry-After so the client knows when to retry")
	}
}

// Login failures must not reveal whether a username exists.
func TestLoginFailureDoesNotRevealAccountExistence(t *testing.T) {
	h, _ := newTestAPI(t)
	known, _ := staffLogin(t, h, "cashier", "salah")
	unknown, _ := staffLogin(t, h, "tidakada", "salah")
	if known.Code != unknown.Code || known.Body.String() != unknown.Body.String() {
		t.Fatalf("responses must be identical: %d %s vs %d %s", known.Code, known.Body.String(), unknown.Code, unknown.Body.String())
	}
}

// An oversized body must be refused instead of being buffered into memory.
func TestOversizedRequestBodyRejected(t *testing.T) {
	h, _ := newTestAPI(t)
	w := doRequest(t, h, http.MethodPost, "/api/v1/staff/auth/login", "",
		`{"username":"`+strings.Repeat("a", 2<<20)+`","password":"x"}`)
	if w.Code != 400 && w.Code != 413 {
		t.Fatalf("oversized body: got %d want 400 or 413", w.Code)
	}
}

// Credentials must never reach the log.
func TestLogsRedactCredentialsAndTokens(t *testing.T) {
	var sink strings.Builder
	h, token := loggingAPI(t, &sink)
	staffMe(t, h, token)
	logged := sink.String()
	for _, secret := range []string{testPassword, token} {
		if secret != "" && strings.Contains(logged, secret) {
			t.Fatalf("log must not contain the secret %q", secret)
		}
	}
}

func deactivate(t *testing.T, pool *pgxpool.Pool, username string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`update staff_users set active=false where username=$1`, username); err != nil {
		t.Fatal(err)
	}
}
