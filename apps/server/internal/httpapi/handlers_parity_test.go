package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func parityJSON(t *testing.T, body string) map[string]any {
	t.Helper()
	var out struct{ Data map[string]any }
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return out.Data
}

func TestMenuEditorActiveCopyAndAdminReads(t *testing.T) {
	h, _, admin, cashier := qrisFixture(t)
	qaAction(t, h, admin, "catalog.upsert_option_group", map[string]any{"group_id": "G1", "name": "Ukuran", "min": 0, "max": 1, "active": true, "version": 0,
		"options": []map[string]any{{"option_id": "O1", "name": "Large", "price_rp": 5000}}})
	// duplicate option ids rejected
	if code, _ := qaAction(t, h, admin, "catalog.upsert_option_group", map[string]any{"group_id": "G9", "name": "x", "min": 0, "max": 1, "version": 0,
		"options": []map[string]any{{"option_id": "D", "name": "a"}, {"option_id": "D", "name": "b"}}}); code != 400 {
		t.Fatalf("duplicate options = %d", code)
	}
	if code, body := qaAction(t, h, admin, "catalog.copy_option_group", map[string]any{"source_group_id": "G1", "group_id": "G1b", "name": "Ukuran XL"}); code != 200 {
		t.Fatalf("copy %d %s", code, body)
	}
	qaAction(t, h, admin, "catalog.upsert_menu", map[string]any{"menu_id": "ME1", "category_id": "C1", "work_group_id": "WG1", "name": "Mocha", "price_rp": 1000, "active": true, "available": true, "version": 0})
	if code, _ := qaAction(t, h, cashier, "catalog.set_menu_active", map[string]any{"menu_id": "ME1", "active": false, "expected_version": 1}); code != 403 {
		t.Fatalf("cashier = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "catalog.set_menu_active", map[string]any{"menu_id": "ME1", "active": false, "expected_version": 99}); code != 409 {
		t.Fatalf("stale = %d", code)
	}
	if code, body := qaAction(t, h, admin, "catalog.set_menu_active", map[string]any{"menu_id": "ME1", "active": false, "expected_version": 1}); code != 200 {
		t.Fatalf("deactivate %d %s", code, body)
	}
	for path, key := range map[string]string{"/api/v1/admin/catalog/menu-items": "menu_items", "/api/v1/admin/catalog/option-groups": "option_groups"} {
		if rec := doRequest(t, h, "GET", path, cashier, ""); rec.Code != 403 {
			t.Fatalf("cashier %s = %d", path, rec.Code)
		}
		rec := doRequest(t, h, "GET", path, admin, "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), key) {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
		if key == "menu_items" && !strings.Contains(rec.Body.String(), `"ME1"`) {
			t.Fatalf("inactive menu missing: %s", rec.Body.String())
		}
		if key == "option_groups" && !strings.Contains(rec.Body.String(), "G1b") {
			t.Fatalf("copied group missing: %s", rec.Body.String())
		}
	}
	// guest catalog hides the inactive menu
	if rec := doRequest(t, h, "GET", "/api/v1/catalog", "", ""); strings.Contains(rec.Body.String(), `"ME1"`) {
		t.Fatalf("inactive menu leaked to guests")
	}
}

func TestResumeOrdersAfterStop(t *testing.T) {
	h, _, admin, _ := qrisFixture(t)
	code, body := qaAction(t, h, admin, "session.stop_orders", map[string]any{"session_id": "qa-gate", "expected_version": 1})
	if code != 200 {
		t.Fatalf("stop %d %s", code, body)
	}
	if code, _ := qaAction(t, h, admin, "session.resume_orders", map[string]any{"session_id": "qa-gate", "expected_version": 1}); code != 409 {
		t.Fatalf("stale resume = %d", code)
	}
	code, body = qaAction(t, h, admin, "session.resume_orders", map[string]any{"session_id": "qa-gate", "expected_version": 2})
	if code != 200 || !strings.Contains(body, "active_accepting") {
		t.Fatalf("resume %d %s", code, body)
	}
}

func TestReserveReleaseGivesQueueNumber(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	if code, body := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("r1", qrisSaleTotal)); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	if _, err := pool.Exec(context.Background(), `update orders set service_type='reserve', order_status='reserve_paid', queue_number=null, payment_status='paid' where code='r1' or id='r1'`); err != nil {
		t.Fatal(err)
	}
	rec := doRequest(t, h, "GET", "/api/v1/staff/orders?status=reserve_paid", cashier, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "r1") {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var version int64
	_ = pool.QueryRow(context.Background(), `select version from orders where id='r1'`).Scan(&version)
	if code, _ := qaAction(t, h, admin, "reserve.release", map[string]any{"order_id": "r1", "expected_version": version + 5}); code != 409 {
		t.Fatalf("stale = %d", code)
	}
	code, out := qaAction(t, h, cashier, "reserve.release", map[string]any{"order_id": "r1", "expected_version": version})
	if code != 200 {
		t.Fatalf("release %d %s", code, out)
	}
	status, _, _, queue, _, _ := orderRow(t, pool, "r1")
	if status != "queued" || queue == nil {
		t.Fatalf("after release %s %v", status, queue)
	}
	if code, _ := qaAction(t, h, cashier, "reserve.release", map[string]any{"order_id": "r1", "expected_version": version}); code != 200 {
		t.Fatalf("repeat release = %d", code)
	}
}

func TestCashRecapAndCreateAccount(t *testing.T) {
	h, _, admin, cashier := qrisFixture(t)
	if code, _ := qaAction(t, h, cashier, "cash.create_account", map[string]any{"cash_account_id": "bca", "name": "BCA", "kind": "bank"}); code != 403 {
		t.Fatalf("cashier create = %d", code)
	}
	if code, body := qaAction(t, h, admin, "cash.create_account", map[string]any{"cash_account_id": "bca", "name": "BCA", "kind": "bank", "opening_rp": 50000}); code != 200 {
		t.Fatalf("create %d %s", code, body)
	}
	if code, _ := qaAction(t, h, admin, "cash.create_account", map[string]any{"cash_account_id": "bca", "name": "BCA", "kind": "bank"}); code != 409 {
		t.Fatalf("dup = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "cash.create_account", map[string]any{"cash_account_id": "x", "name": "X", "kind": "drawer"}); code != 400 {
		t.Fatalf("bad kind = %d", code)
	}
	rec := doRequest(t, h, "GET", "/api/v1/staff/cash-recap?from=2020-01-01&to=2099-01-01", admin, "")
	if rec.Code != 400 { // span > 366 days
		t.Fatalf("span = %d", rec.Code)
	}
	rec = doRequest(t, h, "GET", "/api/v1/staff/cash-recap?from=2026-01-01&to=2026-12-31", admin, "")
	if rec.Code != 200 {
		t.Fatalf("recap = %d %s", rec.Code, rec.Body.String())
	}
	d := parityJSON(t, rec.Body.String())
	if d["in_rp"].(float64) < 50000 && d["opening_rp"].(float64) < 50000 {
		t.Fatalf("opening lost: %v", d)
	}
	if rec := doRequest(t, h, "GET", "/api/v1/staff/cash-recap?from=2026-01-01&to=2026-12-31", cashier, ""); rec.Code != 403 {
		t.Fatalf("cashier range = %d", rec.Code)
	}
	if rec := doRequest(t, h, "GET", "/api/v1/staff/cash-recap", cashier, ""); rec.Code != 200 && rec.Code != 404 {
		t.Fatalf("cashier own = %d %s", rec.Code, rec.Body.String())
	}
}
