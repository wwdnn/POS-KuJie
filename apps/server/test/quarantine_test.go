package test

import (
	"strings"
	"testing"
	"time"
)

// lama: TestSyncQuarantineArchivesAndAdminResolves. The row is archived by the real sync push.
func TestQuarantineListAndAdminResolves(t *testing.T) {
	app, admin, cashier := cashApp(t)
	if out, _ := push(t, app, cashier, pushAction{ID: "n-future", Type: "emergency.match_note", Payload: `{"original_order_code":"K-1"}`, At: time.Now().Add(2 * time.Hour)}); out["n-future"] != "quarantined" {
		t.Fatalf("push = %v", out)
	}
	resolve := func(token string, p string) (int, string) {
		return act(t, app, token, "r-"+p[:12], "sync.resolve_quarantine", p)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/sync/quarantine", cashier, ""); code != 403 {
		t.Fatalf("cashier list = %d", code)
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/sync/quarantine", admin, ""); code != 200 || !strings.Contains(b, "n-future") {
		t.Fatalf("list = %d %s", code, b)
	}
	if code, _ := resolve(cashier, `{"action_id":"n-future","decision":"rejected"}`); code != 403 {
		t.Fatalf("cashier resolve = %d", code)
	}
	if code, _ := resolve(admin, `{"action_id":"n-future","decision":"maybe"}`); code != 400 {
		t.Fatalf("bad decision = %d", code)
	}
	if code, _ := resolve(admin, `{"action_id":"ghost","decision":"rejected"}`); code != 404 {
		t.Fatalf("ghost = %d", code)
	}
	if code, b := resolve(admin, `{"action_id":"n-future","decision":"rejected","note":"jam salah"}`); code != 200 {
		t.Fatalf("resolve = %d %s", code, b)
	}
	if code, _ := resolve(admin, `{"action_id":"n-future","decision":"approved"}`); code != 409 {
		t.Fatalf("flip decision = %d, want 409", code)
	}
	if n := count(t, `select count(*) from emergency_notes`); n != 0 {
		t.Fatal("resolving applied the quarantined action")
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/sync/quarantine", admin, ""); code != 200 || strings.Contains(b, "n-future") {
		t.Fatalf("resolved still listed: %d %s", code, b)
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/sync/quarantine?status=rejected", admin, ""); !strings.Contains(b, "jam salah") || code != 200 {
		t.Fatalf("rejected list = %d %s", code, b)
	}
}
