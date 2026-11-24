package test

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thekujie/server/internal/usecase"
)

// A deactivated cashier must lose access immediately.
func TestStaffTokenStopsWorkingAfterUserDeactivated(t *testing.T) {
	app := newApp(t)
	token := login(t, app, "cashier")
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", token, ""); code != 200 {
		t.Fatalf("active user: got %d want 200", code)
	}
	deactivate(t, "cashier")
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", token, ""); code != 401 {
		t.Fatalf("deactivated user: got %d want 401", code)
	}
}

// Logout is per device; disabling the account ends every session.
func TestRevokeUserEndsEverySessionWhileLogoutIsPerDevice(t *testing.T) {
	app := newApp(t)
	first, second := login(t, app, "cashier"), login(t, app, "cashier")
	if first == second {
		t.Fatal("each login must mint its own token")
	}
	if code, body := do(t, app, "POST", "/api/v1/staff/auth/logout", first, ""); code != 200 {
		t.Fatalf("logout: %d %s", code, body)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", first, ""); code != 401 {
		t.Fatalf("logged out device: got %d want 401", code)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", second, ""); code != 200 {
		t.Fatalf("other device must stay logged in: got %d want 200", code)
	}
	deactivate(t, "cashier")
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", second, ""); code != 401 {
		t.Fatalf("revoked user: got %d want 401", code)
	}
}

// Guessing from one machine is throttled even when usernames rotate.
func TestLoginRateLimitPerClientReturnsRetryAfter(t *testing.T) {
	app := newApp(t)
	var last int
	var retry string
	for i := 0; i < 25; i++ {
		res := request(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("user"+string(rune('a'+i)), "salah"))
		last, retry = res.StatusCode, res.Header.Get("Retry-After")
		res.Body.Close()
		if last == 429 {
			break
		}
	}
	if last != 429 {
		t.Fatalf("guessing must be throttled: got %d want 429", last)
	}
	if retry == "" {
		t.Fatal("429 must carry Retry-After")
	}
}

func TestLoginFailureDoesNotRevealAccountExistence(t *testing.T) {
	app := newApp(t)
	kc, kb := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("cashier", "salah"))
	uc, ub := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("tidakada", "salah"))
	if kc != uc || kb != ub {
		t.Fatalf("responses must be identical: %d %s vs %d %s", kc, kb, uc, ub)
	}
}

func TestOversizedRequestBodyRejected(t *testing.T) {
	app := newApp(t)
	r := httptest.NewRequest("POST", "/api/v1/staff/auth/login", strings.NewReader(`{"username":"`+strings.Repeat("a", 2<<20)+`","password":"x"}`))
	r.Header.Set("Content-Type", "application/json")
	res, err := app.Test(r, -1)
	code := 413
	if err == nil { // Fiber may refuse before replying (error) or answer 413
		code = res.StatusCode
	}
	if code != 400 && code != 413 {
		t.Fatalf("oversized body: got %d want 400 or 413", code)
	}
}

// Wrong token 401, cashier on admin route 403, no token 401: same status for the same cause.
func TestAuthGateStatuses(t *testing.T) {
	app := newApp(t)
	admin, cashier := loginAsBoth(t, app)
	for name, c := range map[string]struct {
		token string
		want  int
	}{"no token": {"", 401}, "wrong token": {"salah", 401}, "cashier": {cashier, 403}, "admin": {admin, 200}} {
		if code, body := do(t, app, "GET", "/api/v1/admin/users", c.token, ""); code != c.want {
			t.Errorf("%s = %d %s want %d", name, code, body, c.want)
		}
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", cashier, ""); code != 200 {
		t.Fatalf("cashier me = %d", code)
	}
	if code, _ := do(t, app, "GET", "/api/v1/tidak-ada", "", ""); code != 404 {
		t.Fatalf("unknown path = %d want 404", code)
	}
}

// Password and token are stored only as hash/fingerprint.
func TestLoginStoresNoUsableSecret(t *testing.T) {
	app := newApp(t)
	token := login(t, app, "cashier")
	if n := count(t, `select count(*) from staff_sessions where token_hash = convert_to(?, 'UTF8')`, token); n != 0 {
		t.Fatal("token stored as is")
	}
	if code, body := do(t, app, "GET", "/api/v1/staff/me", token, ""); code != 200 || !strings.Contains(body, `"cashier"`) {
		t.Fatalf("me = %d %s", code, body)
	}
}

// Wrong password, unknown account, and inactive account look the same.
func TestLoginGivesOneAnswerForEveryWrongAttempt(t *testing.T) {
	app := newApp(t)
	seedUser(t, "ex", "mantan", "cashier", testPassword, false)
	var first string
	for i, b := range []string{loginBody("cashier", "sandi-salah"), loginBody("tidak-ada", "apa-saja"), loginBody("mantan", testPassword)} {
		code, body := do(t, app, "POST", "/api/v1/staff/auth/login", "", b)
		if code != 401 {
			t.Fatalf("attempt %d = %d", i, code)
		}
		if i == 0 {
			first = body
		} else if body != first {
			t.Fatalf("different answer: %s vs %s", body, first)
		}
	}
}

// Failed attempts are committed even though login is rejected, then lock; lock expires.
func TestLoginLocksAfterRepeatedFailures(t *testing.T) {
	app := newApp(t)
	for i := 0; i < usecase.MaxLoginFailures; i++ {
		if code, _ := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("cashier", "salah")); code != 401 {
			t.Fatalf("attempt %d = %d", i, code)
		}
	}
	// the failures were committed although each login was rejected
	if n := count(t, `select count(*) from login_attempts where username='cashier' and locked_until is not null`); n != 1 {
		t.Fatalf("lock not committed: %d", n)
	}
	// correct password is refused while locked
	res := request(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("cashier", testPassword))
	res.Body.Close()
	if res.StatusCode != 429 || res.Header.Get("Retry-After") == "" {
		t.Fatalf("locked account = %d retry-after %q", res.StatusCode, res.Header.Get("Retry-After"))
	}
	exec(t, `update login_attempts set locked_until = ? where username='cashier'`, time.Now().Add(-time.Minute))
	if code, body := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("cashier", testPassword)); code != 200 {
		t.Fatalf("lock must expire: %d %s", code, body)
	}
}

func TestSuccessfulLoginClearsTheFailureCount(t *testing.T) {
	app := newApp(t)
	for i := 0; i < usecase.MaxLoginFailures-1; i++ {
		do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("cashier", "salah"))
	}
	login(t, app, "cashier")
	if n := count(t, `select count(*) from login_attempts where username='cashier'`); n != 0 {
		t.Fatalf("failure count not cleared: %d", n)
	}
}

// Two parallel guesses must not hide each other from the lockout.
func TestConcurrentGuessesStillCountTowardsTheLock(t *testing.T) {
	app := newApp(t)
	done := make(chan struct{})
	for i := 0; i < usecase.MaxLoginFailures; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			request(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("cashier", "salah")).Body.Close()
		}()
	}
	for i := 0; i < usecase.MaxLoginFailures; i++ {
		<-done
	}
	if n := count(t, `select count(*) from login_attempts where username='cashier' and (locked_until is not null or failures >= ?)`, usecase.MaxLoginFailures); n != 1 {
		t.Fatal("parallel guesses lost from the count")
	}
}

// Idle 30 min and absolute 8 h both end a session (clock moved by rewriting timestamps).
func TestStaffSessionExpiresWhenIdleAndWhenTooOld(t *testing.T) {
	app := newApp(t)
	idle := login(t, app, "cashier")
	exec(t, `update staff_sessions set last_seen_at = now() - ?::interval`, (usecase.StaffIdleTimeout + time.Minute).String())
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", idle, ""); code != 401 {
		t.Fatalf("idle session alive: %d", code)
	}

	old := login(t, app, "cashier")
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", old, ""); code != 200 {
		t.Fatalf("active session cut early: %d", code)
	}
	exec(t, `update staff_sessions set expires_at = now() - interval '1 minute', created_at = now() - interval '9 hours' where revoked_at is null`)
	if code, _ := do(t, app, "GET", "/api/v1/staff/me", old, ""); code != 401 {
		t.Fatalf("session past absolute limit alive: %d", code)
	}
}
