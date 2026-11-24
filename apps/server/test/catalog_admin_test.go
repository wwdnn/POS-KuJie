package test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

// act1 mints a unique action id: reuse `act` with a fixed id to test idempotency instead.

func TestAdminCatalogMastersListInactiveRowsAndVersions(t *testing.T) {
	app, admin, cashier := qaApp(t)
	act1(t, app, admin, "catalog.upsert_category", map[string]any{"category_id": "C2", "name": "Makanan", "active": true, "version": 0})
	act1(t, app, admin, "catalog.upsert_category", map[string]any{"category_id": "C3", "name": "Beku", "active": false, "version": 0})
	act1(t, app, admin, "catalog.upsert_work_group", map[string]any{"group_id": "WG2", "name": "Dapur", "active": false, "version": 0})

	type row struct {
		ID      string `json:"category_id"`
		GID     string `json:"group_id"`
		Active  bool   `json:"active"`
		Version int64  `json:"version"`
	}
	for _, tc := range []struct{ path, key string }{
		{"/api/v1/admin/catalog/categories", "categories"},
		{"/api/v1/admin/catalog/work-groups", "work_groups"},
	} {
		if code, _ := do(t, app, "GET", tc.path, "", ""); code != 401 {
			t.Fatalf("anonymous %s = %d", tc.path, code)
		}
		if code, body := do(t, app, "GET", tc.path, cashier, ""); code != 403 {
			t.Fatalf("cashier %s = %d %s", tc.path, code, body)
		}
		res := request(t, app, "GET", tc.path, admin, "")
		if ct := res.Header.Get("Content-Type"); res.StatusCode != 200 || !strings.Contains(ct, "application/json") {
			t.Fatalf("admin %s = %d %s", tc.path, res.StatusCode, ct)
		}
		var body struct {
			Data map[string][]row `json:"data"`
		}
		if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		rows := body.Data[tc.key]
		if tc.key == "categories" {
			if len(rows) < 2 {
				t.Fatalf("categories = %d, master list must include every row", len(rows))
			}
			inactive := false
			for _, c := range rows {
				if c.ID == "C1" && (c.Version < 1 || !c.Active) {
					t.Fatalf("C1 = %+v, version must be quoted", c)
				}
				inactive = inactive || !c.Active
			}
			if !inactive {
				t.Fatal("master list must include inactive categories")
			}
			continue
		}
		var wg2 *row
		for i := range rows {
			if rows[i].GID == "WG2" {
				wg2 = &rows[i]
			}
		}
		if wg2 == nil || wg2.Active || wg2.Version != 1 {
			t.Fatalf("WG2 = %+v, inactive row with version 1 must be listed", wg2)
		}
	}
}

func TestAdminMastersVersionDrivesUpsertConflict(t *testing.T) {
	app, admin, _ := qaApp(t)
	_, body := do(t, app, "GET", "/api/v1/admin/catalog/work-groups", admin, "")
	var out struct {
		Data struct {
			WorkGroups []struct {
				ID      string `json:"group_id"`
				Version int64  `json:"version"`
			} `json:"work_groups"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	var version int64 = -1
	for _, g := range out.Data.WorkGroups {
		if g.ID == "WG1" {
			version = g.Version
		}
	}
	if version < 1 {
		t.Fatalf("WG1 missing from masters: %s", body)
	}
	code, resp := act1(t, app, admin, "catalog.upsert_work_group", map[string]any{"group_id": "WG1", "name": "Bar", "active": true, "version": version + 5})
	if code != 409 || !strings.Contains(resp, "VERSION_CONFLICT") {
		t.Fatalf("stale version upsert = %d %s, want 409 VERSION_CONFLICT", code, resp)
	}
}

// was postgres TestCatalogRepositoryReadsSnapshot: options, required flag and links through the guest endpoint.
func TestCatalogSnapshotCarriesOptionGroupsAndRequiredFlag(t *testing.T) {
	app, admin, _ := qaApp(t)
	if code, body := act1(t, app, admin, "catalog.upsert_option_group", map[string]any{
		"group_id": "size", "name": "Ukuran", "min": 1, "max": 1, "required": true, "active": true, "version": 0,
		"options": []map[string]any{{"option_id": "large", "name": "Large", "price_rp": 3000, "active": true}}}); code != 200 {
		t.Fatalf("option group = %d %s", code, body)
	}
	if code, body := act1(t, app, admin, "catalog.upsert_menu", map[string]any{"menu_id": "M1", "category_id": "C1", "work_group_id": "WG1", "name": "Es Kopi Susu", "price_rp": 22000, "active": true, "available": true, "option_group_ids": []string{"size"}, "version": 1}); code != 200 {
		t.Fatalf("link = %d %s", code, body)
	}
	_, body := do(t, app, "GET", "/api/v1/customer/catalog", "", "")
	var out struct {
		Data struct {
			Categories []map[string]any `json:"categories"`
			Items      []struct {
				ID     string   `json:"menu_id"`
				Groups []string `json:"option_group_ids"`
			} `json:"items"`
			OptionGroups []struct {
				ID       string `json:"group_id"`
				Required bool   `json:"required"`
				Options  []struct {
					PriceRp int64 `json:"price_rp"`
				} `json:"options"`
			} `json:"option_groups"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	d := out.Data
	if len(d.Categories) != 1 || len(d.Items) != 1 || len(d.Items[0].Groups) != 1 || d.Items[0].Groups[0] != "size" {
		t.Fatalf("snapshot = %s", body)
	}
	if len(d.OptionGroups) != 1 || !d.OptionGroups[0].Required || len(d.OptionGroups[0].Options) != 1 || d.OptionGroups[0].Options[0].PriceRp != 3000 {
		t.Fatalf("option groups = %s", body)
	}
}

// --- settings (was postgres/settings_test.go) ---

func settingsOf(t *testing.T, app interface{}, get func() string) map[string]any {
	t.Helper()
	var m map[string]any
	var out struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(get()), &out); err != nil {
		t.Fatal(err)
	}
	m = out.Data
	return m
}

func TestSettingsStartFromSeededDefaultsAndBumpRevision(t *testing.T) {
	app, admin, _ := qaApp(t)
	read := func() map[string]any {
		return settingsOf(t, app, func() string { _, b := do(t, app, "GET", "/api/v1/staff/settings", admin, ""); return b })
	}
	before := read()
	if before["cash_rounding_mode"] != "none" || before["rounding_multiple_rp"] != float64(0) || before["takeaway_fee_rp"] != float64(2000) || before["configuration_revision"].(float64) < 1 {
		t.Fatalf("initial = %v", before)
	}
	code, body := do(t, app, "PUT", "/api/v1/staff/settings", admin, `{"cash_rounding_mode":"up","rounding_multiple_rp":500,"takeaway_fee_rp":3000}`)
	if code != 200 {
		t.Fatalf("put = %d %s", code, body)
	}
	after := read()
	if after["configuration_revision"] != before["configuration_revision"].(float64)+1 || after["cash_rounding_mode"] != "up" || after["takeaway_fee_rp"] != float64(3000) {
		t.Fatalf("after = %v", after)
	}
}

func TestSettingsConcurrentUpdatesProduceDistinctRevisions(t *testing.T) {
	app, admin, _ := qaApp(t)
	var wg sync.WaitGroup
	revs := make(chan string, 2)
	for _, fee := range []int{4000, 5000} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, body := do(t, app, "PUT", "/api/v1/staff/settings", admin, fmt.Sprintf(`{"cash_rounding_mode":"down","rounding_multiple_rp":1000,"takeaway_fee_rp":%d}`, fee))
			if code != 200 {
				t.Errorf("put = %d %s", code, body)
			}
			var out struct {
				Data struct {
					Revision float64 `json:"configuration_revision"`
				} `json:"data"`
			}
			json.Unmarshal([]byte(body), &out)
			revs <- fmt.Sprint(out.Data.Revision)
		}()
	}
	wg.Wait()
	close(revs)
	seen := map[string]bool{}
	for r := range revs {
		if seen[r] {
			t.Fatalf("two updates share revision %s", r)
		}
		seen[r] = true
	}
	if len(seen) != 2 {
		t.Fatalf("revisions = %v", seen)
	}
}

func TestSettingsRejectIncoherentRoundingWithoutChange(t *testing.T) {
	app, admin, _ := qaApp(t)
	for _, body := range []string{
		`{"cash_rounding_mode":"up","rounding_multiple_rp":0,"takeaway_fee_rp":2000}`,
		`{"cash_rounding_mode":"none","rounding_multiple_rp":500,"takeaway_fee_rp":2000}`,
		`{"cash_rounding_mode":"sideways","rounding_multiple_rp":500,"takeaway_fee_rp":2000}`,
		`{"cash_rounding_mode":"up","rounding_multiple_rp":500,"takeaway_fee_rp":-1}`,
	} {
		if code, resp := do(t, app, "PUT", "/api/v1/staff/settings", admin, body); code != 400 {
			t.Fatalf("%s = %d %s", body, code, resp)
		}
	}
	if n := count(t, `select count(*) from cash_settings where cash_rounding_mode='none' and rounding_multiple_rp=0 and takeaway_fee_rp=2000 and revision=1`); n != 1 {
		t.Fatal("a rejected update changed the settings row")
	}
}

// --- action ledger (was postgres/action_test.go + application/action_test.go) ---

func TestActionLedgerStoresResultAndReplaysDuplicateOnce(t *testing.T) {
	app, admin, _ := qaApp(t)
	body := `{"category_id":"C7","name":"Teh","active":true,"version":0}`
	c1, b1 := act(t, app, admin, "dup-1", "catalog.upsert_category", body)
	// canonical duplicate: same JSON, different whitespace/key order
	c2, b2 := act(t, app, admin, "dup-1", "catalog.upsert_category", `{ "version":0, "active":true, "name":"Teh", "category_id":"C7" }`)
	data := func(b string) string { // stored replies come back from jsonb (key order), meta is per request
		var o struct {
			Data map[string]any `json:"data"`
		}
		json.Unmarshal([]byte(b), &o)
		return fmt.Sprint(o.Data)
	}
	if c1 != 200 || c2 != 200 || data(b1) != data(b2) {
		t.Fatalf("first=%d %s second=%d %s", c1, b1, c2, b2)
	}
	for q, want := range map[string]int{
		`select count(*) from processed_actions where action_id='dup-1'`:                                  1,
		`select count(*) from change_log where operation='catalog.upsert_category' and entity_id='dup-1'`: 1,
		`select count(*) from audit_log where action='catalog.upsert_category' and entity_id='dup-1'`:     1,
		`select count(*) from menu_categories where id='C7'`:                                              1,
	} {
		if n := count(t, q); n != want {
			t.Fatalf("%s = %d, want %d", q, n, want)
		}
	}
}

func TestActionLedgerRollsBackOnApplyError(t *testing.T) {
	app, admin, _ := qaApp(t)
	before := count(t, `select count(*) from change_log`)
	// unknown category: the handler fails after the ledger started, nothing may persist
	code, _ := act(t, app, admin, "bad-1", "catalog.upsert_menu", `{"menu_id":"MX","category_id":"NOPE","work_group_id":"WG1","name":"X","price_rp":1000,"active":true,"version":0}`)
	if code < 400 {
		t.Fatalf("code = %d", code)
	}
	if n := count(t, `select count(*) from processed_actions where action_id='bad-1'`); n != 0 {
		t.Fatalf("failed action stored a ledger row: %d", n)
	}
	if n := count(t, `select count(*) from change_log`); n != before {
		t.Fatalf("change_log grew %d -> %d on failure", before, n)
	}
	if n := count(t, `select count(*) from menu_items where id='MX'`); n != 0 {
		t.Fatal("failed action left a menu row")
	}
}

func TestActionLedgerSerializesConcurrentSameAction(t *testing.T) {
	app, admin, _ := qaApp(t)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code, body := act(t, app, admin, "race-1", "catalog.upsert_category", `{"category_id":"C8","name":"Race","active":true,"version":0}`); code != 200 {
				t.Errorf("race = %d %s", code, body)
			}
		}()
	}
	wg.Wait()
	if n := count(t, `select count(*) from change_log where operation='catalog.upsert_category' and payload::text like '%C8%'`); n != 1 {
		t.Fatalf("applied %d times", n)
	}
	if n := count(t, `select count(*) from processed_actions where action_id='race-1'`); n != 1 {
		t.Fatalf("ledger rows = %d", n)
	}
}

// --- ticket template (was httpapi/handlers_ticket_test.go) ---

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
	app, admin, cashier := qaApp(t)
	var title string
	var rev int64
	if err := db.Raw(`select title,revision from ticket_template where group_id='WG1'`).Row().Scan(&title, &rev); err != nil || title != "Bar" || rev != 1 {
		t.Fatalf("auto row = %q %d %v", title, rev, err)
	}
	exec(t, `insert into work_groups(id,name,active,version) values('OLD','Dapur',true,1)`)
	exec(t, `delete from ticket_template`)
	sql, err := os.ReadFile("../db/migrations/0014_ticket_template.sql")
	if err != nil {
		t.Fatal(err)
	}
	exec(t, string(sql)[strings.Index(string(sql), "insert into"):])
	if n := count(t, `select count(*) from ticket_template where footer='' and revision=1 and title=(select name from work_groups g where g.id=group_id)`); n != 2 {
		t.Fatalf("backfilled = %d, want 2", n)
	}
	exec(t, `delete from ticket_template where group_id='OLD'`) // title fallback when the row is gone
	for _, token := range []string{admin, cashier} {
		code, body := do(t, app, "GET", "/api/v1/staff/settings/tickets", token, "")
		got := ticketsOf(t, body)
		if code != 200 || len(got) != 2 || got[0]["group_id"] != "WG1" || got[1]["group_id"] != "OLD" || got[1]["title"] != "Dapur" || got[1]["revision"] != float64(0) {
			t.Fatalf("read = %d %s", code, body)
		}
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/settings/tickets", "", ""); code != 401 {
		t.Fatalf("anon = %d", code)
	}
}

func TestTicketTemplateUpdate(t *testing.T) {
	app, admin, cashier := qaApp(t)
	upd := func(token string, p map[string]any) (int, string) {
		return act1(t, app, token, "group.ticket_update", p)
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
	if code, b := upd(admin, map[string]any{"group_id": "WG1", "title": strings.Repeat("é", 40), "footer": strings.Repeat("é", 100), "expected_revision": 2}); code != 200 {
		t.Fatalf("limits = %d %s", code, b)
	}
	audits := count(t, `select count(*) from audit_log where action='group.ticket_update' and actor_id='admin'`)
	changes := count(t, `select count(*) from change_log where operation='ticket_template.upsert' and entity_id='WG1'`)
	if audits != 2 || changes != 2 {
		t.Fatalf("audit=%d change=%d", audits, changes)
	}
	// sync pull arrives in T106; the change_log row is what it will carry.
	if n := count(t, `select count(*) from change_log where operation='ticket_template.upsert' and payload::text like '%group_id%'`); n != 2 {
		t.Fatalf("change payload lacks group_id: %d", n)
	}
	if _, body := do(t, app, "GET", "/api/v1/staff/settings/receipt-template", cashier, ""); !strings.Contains(body, `"revision":0`) {
		t.Fatalf("receipt changed: %s", body)
	}
	// cascade
	if err := db.Exec(`delete from work_groups where id='WG1'`).Error; err == nil {
		t.Fatal("group in use by menu must not delete")
	}
	exec(t, `delete from menu_items`)
	exec(t, `delete from work_groups where id='WG1'`)
	if n := count(t, `select count(*) from ticket_template`); n != 0 {
		t.Fatalf("cascade left %d rows", n)
	}
}

// lama: TestActionExecuteRejectsReusedIDWithDifferentPayload
func TestActionLedgerRejectsReusedIDWithDifferentPayloadWithoutApplying(t *testing.T) {
	app, admin, _ := qaApp(t)
	if code, b := act(t, app, admin, "reuse-1", "catalog.upsert_category", `{"category_id":"C9","name":"Teh","active":true,"version":0}`); code != 200 {
		t.Fatalf("first = %d %s", code, b)
	}

	code, b := act(t, app, admin, "reuse-1", "catalog.upsert_category", `{"category_id":"C9","name":"Kopi","active":true,"version":0}`)
	if code != 409 || !strings.Contains(b, "IDEMPOTENCY_KEY_REUSED") {
		t.Fatalf("reused = %d %s", code, b)
	}
	if n := count(t, `select count(*) from menu_categories where id='C9' and name='Teh'`); n != 1 {
		t.Fatal("reused action id was applied")
	}
}
