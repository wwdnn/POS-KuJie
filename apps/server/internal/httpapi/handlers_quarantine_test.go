package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func pushAt(t *testing.T, h http.Handler, token, id, typ, payload string, at time.Time) map[string]any {
	t.Helper()
	return p6Push(t, h, token, fmt.Sprintf(`{"actions":[{"action_id":%q,"type":%q,"payload":%s,"occurred_at":%q}]}`, id, typ, payload, at.Format(time.RFC3339)))[0]
}

// FR96: a future-stamped action is archived, not applied, and only admin decides.
func TestSyncQuarantineArchivesAndAdminResolves(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	note := `{"original_order_code":"K-1","items":"1 kopi"}`
	out := pushAt(t, h, cashier, "n-future", "emergency.match_note", note, time.Now().Add(2*time.Hour))
	if out["outcome"] != "quarantined" || out["business_applied"] != false || out["durably_archived"] != true {
		t.Fatalf("outcome = %v", out)
	}
	if n := count(t, pool, `select count(*) from emergency_notes`); n != 0 {
		t.Fatalf("quarantined note applied: %d", n)
	}
	pushAt(t, h, cashier, "n-future", "emergency.match_note", note, time.Now().Add(2*time.Hour)) // resend
	if n := count(t, pool, `select count(*) from sync_quarantine`); n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
	if code, _ := p6Get(t, h, cashier, "/api/v1/staff/sync/quarantine"); code != 403 {
		t.Fatalf("cashier list = %d", code)
	}
	code, body := p6Get(t, h, admin, "/api/v1/staff/sync/quarantine")
	if items, _ := body["data"].(map[string]any)["items"].([]any); code != 200 || len(items) != 1 {
		t.Fatalf("list = %d %v", code, body)
	}
	if code, _ := qaAction(t, h, cashier, "sync.resolve_quarantine", map[string]any{"action_id": "n-future", "decision": "rejected"}); code != 403 {
		t.Fatalf("cashier resolve = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "sync.resolve_quarantine", map[string]any{"action_id": "n-future", "decision": "maybe"}); code != 400 {
		t.Fatalf("bad decision = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "sync.resolve_quarantine", map[string]any{"action_id": "ghost", "decision": "rejected"}); code != 404 {
		t.Fatalf("ghost = %d", code)
	}
	if code, o := qaAction(t, h, admin, "sync.resolve_quarantine", map[string]any{"action_id": "n-future", "decision": "rejected", "note": "jam salah"}); code != 200 {
		t.Fatalf("resolve = %d %s", code, o)
	}
	if code, _ := qaAction(t, h, admin, "sync.resolve_quarantine", map[string]any{"action_id": "n-future", "decision": "approved"}); code != 409 {
		t.Fatalf("flip decision = %d, want 409", code)
	}
	_, body = p6Get(t, h, admin, "/api/v1/staff/sync/quarantine")
	if items, _ := body["data"].(map[string]any)["items"].([]any); len(items) != 0 {
		t.Fatalf("resolved still listed: %v", items)
	}
}

// Paper number: unique per session, ignoring case and padding.
func TestPaperNumberUnique(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	now := time.Now()
	if o := pushAt(t, h, cashier, "n1", "emergency.match_note", `{"original_order_code":"K-7","items":"a"}`, now); o["outcome"] != "accepted" {
		t.Fatalf("first = %v", o)
	}
	o := pushAt(t, h, cashier, "n2", "emergency.match_note", `{"original_order_code":" k-7 ","items":"b"}`, now)
	if o["outcome"] != "conflict" || o["code"] != "PAPER_NUMBER_USED" {
		t.Fatalf("dup = %v", o)
	}
	if o := pushAt(t, h, cashier, "n1", "emergency.match_note", `{"original_order_code":"K-7","items":"a"}`, now); o["outcome"] != "accepted" {
		t.Fatalf("same note resend = %v", o)
	}
	if n := count(t, pool, `select count(*) from emergency_notes`); n != 1 {
		t.Fatalf("notes = %d", n)
	}
	for path, want := range map[string]bool{"K-7": true, "k-8": false} {
		_, body := p6Get(t, h, cashier, "/api/v1/staff/paper-numbers/"+path)
		if got := body["data"].(map[string]any)["used"]; got != want {
			t.Fatalf("%s used = %v", path, got)
		}
	}
	req := httptest.NewRequest("GET", "/api/v1/staff/paper-numbers/K-7", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 401 || strings.Contains(rec.Body.String(), "used") {
		t.Fatalf("anon = %d", rec.Code)
	}
}
