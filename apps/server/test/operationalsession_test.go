package test

import (
	"strings"
	"testing"
)

// No open shift is a normal answer ("not_open"), not an error.
func TestCurrentSessionReportsAbsenceDistinctly(t *testing.T) {
	app := newApp(t)
	cashier := login(t, app, "cashier")
	code, body := do(t, app, "GET", "/api/v1/staff/operational-sessions/current", cashier, "")
	if code != 200 || !strings.Contains(body, `"status":"not_open"`) {
		t.Fatalf("current = %d %s", code, body)
	}
	exec(t, `insert into operational_sessions(id,status,cash_account_id,opened_at,opened_by,version) values ('s1','active_accepting','drawer',now(),'cashier',1)`)
	code, body = do(t, app, "GET", "/api/v1/staff/operational-sessions/current", cashier, "")
	if code != 200 || !strings.Contains(body, `"session_id":"s1"`) || !strings.Contains(body, `"active_accepting"`) {
		t.Fatalf("open current = %d %s", code, body)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/operational-sessions/current", "", ""); code != 401 {
		t.Fatalf("anonymous = %d", code)
	}
}
