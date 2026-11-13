package httpapi

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func ticketsOf(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out struct {
		Data struct {
			Tickets []map[string]any `json:"tickets"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.Tickets
}

func TestTicketTemplateBackfillAndAutoRow(t *testing.T) {
	h, pool, admin, cashier := brandFixture(t)
	ctx := context.Background()
	// qaSeed created WG1 through the action: row exists automatically, title = name.
	var title string
	var rev int64
	if err := pool.QueryRow(ctx, `select title,revision from ticket_template where group_id='WG1'`).Scan(&title, &rev); err != nil || title != "Bar" || rev != 1 {
		t.Fatalf("auto row = %q %d %v", title, rev, err)
	}
	// backfill: legacy group without a row, run the migration's insert.
	if _, err := pool.Exec(ctx, `insert into work_groups(id,name,active,version) values('OLD','Dapur',true,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `delete from ticket_template`); err != nil {
		t.Fatal(err)
	}
	sql, err := os.ReadFile("../postgres/migrations/0014_ticket_template.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, string(sql)[strings.Index(string(sql), "insert into"):]); err != nil {
		t.Fatal(err)
	}
	var n int
	pool.QueryRow(ctx, `select count(*) from ticket_template where footer='' and revision=1 and title=(select name from work_groups g where g.id=group_id)`).Scan(&n)
	if n != 2 {
		t.Fatalf("backfilled = %d, want 2", n)
	}
	// both roles read; title fallback when the row is gone
	pool.Exec(ctx, `delete from ticket_template where group_id='OLD'`)
	for _, token := range []string{admin, cashier} {
		rec := doRequest(t, h, "GET", "/api/v1/staff/settings/tickets", token, "")
		got := ticketsOf(t, rec.Body.String())
		if rec.Code != 200 || len(got) != 2 || got[0]["group_id"] != "WG1" || got[1]["group_id"] != "OLD" || got[1]["title"] != "Dapur" || got[1]["revision"] != float64(0) {
			t.Fatalf("read = %d %s", rec.Code, rec.Body.String())
		}
	}
	if rec := doRequest(t, h, "GET", "/api/v1/staff/settings/tickets", "", ""); rec.Code != 401 {
		t.Fatalf("anon = %d", rec.Code)
	}
}

func TestTicketTemplateUpdate(t *testing.T) {
	h, pool, admin, cashier := brandFixture(t)
	ctx := context.Background()
	upd := func(token string, p map[string]any) (int, string) {
		return qaAction(t, h, token, "group.ticket_update", p)
	}
	ok := map[string]any{"group_id": "WG1", "title": "  DAPUR  ", "footer": "Cek ulang", "expected_revision": 1}
	if code, b := upd(admin, ok); code != 200 || !strings.Contains(b, `"title":"DAPUR"`) || !strings.Contains(b, `"revision":2`) {
		t.Fatalf("update = %d %s", code, b)
	}
	if code, b := upd(admin, ok); code != 409 || !strings.Contains(b, "VERSION_CONFLICT") {
		t.Fatalf("stale = %d %s", code, b)
	}
	if code, _ := upd(cashier, map[string]any{"group_id": "WG1", "title": "X", "footer": "", "expected_revision": 2}); code != 403 {
		t.Fatalf("cashier = %d", code)
	}
	if code, b := upd("", ok); code != 401 {
		t.Fatalf("anon = %d %s", code, b)
	}
	bad := map[string]map[string]any{
		"unknown group": {"group_id": "NOPE", "title": "A", "expected_revision": 0},
		"empty title":   {"group_id": "WG1", "title": "   ", "expected_revision": 2},
		"title 41":      {"group_id": "WG1", "title": strings.Repeat("a", 41), "expected_revision": 2},
		"footer 101":    {"group_id": "WG1", "title": "A", "footer": strings.Repeat("a", 101), "expected_revision": 2},
		"title Cf":      {"group_id": "WG1", "title": "A\u200bB", "expected_revision": 2},
		"title control": {"group_id": "WG1", "title": "A\nB", "expected_revision": 2},
		"footer Cf":     {"group_id": "WG1", "title": "A", "footer": "x\u202ey", "expected_revision": 2},
		"no revision":   {"group_id": "WG1", "title": "A"},
	}
	for name, p := range bad {
		if code, b := upd(admin, p); code != 400 {
			t.Fatalf("%s = %d %s", name, code, b)
		}
	}
	// boundaries: 40 and 100 code points (multi-byte) pass
	if code, b := upd(admin, map[string]any{"group_id": "WG1", "title": strings.Repeat("é", 40), "footer": strings.Repeat("é", 100), "expected_revision": 2}); code != 200 {
		t.Fatalf("limits = %d %s", code, b)
	}
	var audits, changes int
	pool.QueryRow(ctx, `select count(*) from audit_log where action='group.ticket_update' and actor_id='admin'`).Scan(&audits)
	pool.QueryRow(ctx, `select count(*) from change_log where operation='ticket_template.upsert' and entity_id='WG1'`).Scan(&changes)
	if audits != 2 || changes != 2 {
		t.Fatalf("audit=%d change=%d", audits, changes)
	}
	// cashier receives the event through sync pull
	sync := doRequest(t, h, "GET", "/api/v1/sync/changes?limit=100", cashier, "")
	if !strings.Contains(sync.Body.String(), "ticket_template.upsert") || !strings.Contains(sync.Body.String(), "group_id") {
		t.Fatalf("sync lacks ticket change: %s", sync.Body.String())
	}
	// receipt template untouched
	if rec := doRequest(t, h, "GET", "/api/v1/staff/settings/receipt-template", cashier, ""); !strings.Contains(rec.Body.String(), `"revision":0`) {
		t.Fatalf("receipt changed: %s", rec.Body.String())
	}
	// cascade
	if _, err := pool.Exec(ctx, `delete from work_groups where id='WG1'`); err == nil {
		t.Fatal("group in use by menu must not delete") // menu M1 references it
	}
	pool.Exec(ctx, `delete from menu_items`)
	if _, err := pool.Exec(ctx, `delete from work_groups where id='WG1'`); err != nil {
		t.Fatal(err)
	}
	var left int
	pool.QueryRow(ctx, `select count(*) from ticket_template`).Scan(&left)
	if left != 0 {
		t.Fatalf("cascade left %d rows", left)
	}
}
