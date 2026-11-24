package test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

// Old tests from httpapi (wave/qa/hardening/m8) whose asserts had no equivalent in test/.
// Fixture: qaApp (table T1/TOKEN1, C1, WG1, M1 = 22000) plus an open shift "qa-gate" with a 100.000 float.

func qaGate(t *testing.T) (app *fiber.App, admin, cashier string) {
	t.Helper()
	app, admin, cashier = qaApp(t)
	if code, b := act1(t, app, admin, "session.open", map[string]any{"session_id": "qa-gate", "cash_account_id": "drawer", "physical_amount_rp": 100000}); code != 200 {
		t.Fatalf("open shift = %d %s", code, b)
	}
	return
}

// start gate: goroutines collide without sleeps.
func gate(n int, fn func(i int)) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn(i)
		}()
	}
	close(start)
	wg.Wait()
}

// 2 x 22000 + 2000 takeaway fee.
const qaTotal = 46000

func qaSale(id string) map[string]any {
	return map[string]any{"order_id": id, "service_type": "takeaway", "customer_label": "Budi", "accepted_total_rp": qaTotal,
		"items": []map[string]any{{"menu_id": "M1", "quantity": 2}}}
}

// qaWebOrder: guest dine-in order of one M1 at table T1; returns the session.
func qaWebOrder(t *testing.T, app *fiber.App, id string) (custSession, string) {
	t.Helper()
	s := openT1(t, app)
	body := fmt.Sprintf(`{"order_id":%q,"service_type":"dine_in","accepted_total_rp":22000,"items":[{"item_id":"x-%s","menu_id":"M1","quantity":1}]}`, id, id)
	code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", id, body)
	if code != 201 {
		t.Fatalf("web order %s = %d %s", id, code, b)
	}
	return s, b
}

// lama: TestWaveCatalogValidationAndCopy
func TestCatalogActionValidationAndCopy(t *testing.T) {
	app, admin, _ := qaGate(t)
	bad := func(typ string, p map[string]any, want int) {
		t.Helper()
		if code, body := act1(t, app, admin, typ, p); code != want {
			t.Fatalf("%s %v = %d want %d: %s", typ, p, code, want, body)
		}
	}
	menu := func(over map[string]any) map[string]any {
		p := map[string]any{"menu_id": "MX", "category_id": "C1", "work_group_id": "WG1", "name": "X", "price_rp": 1000, "active": true, "version": 0}
		for k, v := range over {
			p[k] = v
		}
		return p
	}
	bad("catalog.upsert_menu", menu(map[string]any{"price_rp": -1}), 400)
	bad("catalog.upsert_menu", menu(map[string]any{"name": ""}), 400)
	bad("catalog.upsert_menu", menu(map[string]any{"name": strings.Repeat("a", 101)}), 400)
	bad("catalog.upsert_menu", menu(map[string]any{"category_id": ""}), 400)
	bad("catalog.upsert_menu", menu(map[string]any{"option_group_ids": []string{"a", "a"}}), 400)
	bad("catalog.upsert_menu", menu(nil), 200)
	bad("catalog.upsert_menu", menu(map[string]any{"version": 5}), 409)

	grp := func(over map[string]any) map[string]any {
		p := map[string]any{"group_id": "GX", "name": "g", "min": 0, "max": 1, "version": 0,
			"options": []map[string]any{{"option_id": "OX1", "name": "a", "price_rp": 100}}}
		for k, v := range over {
			p[k] = v
		}
		return p
	}
	bad("catalog.upsert_option_group", grp(map[string]any{"min": 2, "max": 1}), 400)
	bad("catalog.upsert_option_group", grp(map[string]any{"max": 0}), 400)
	bad("catalog.upsert_option_group", grp(map[string]any{"options": []map[string]any{{"option_id": "O", "name": "a", "price_rp": -1}}}), 400)
	many := make([]map[string]any, 21)
	for i := range many {
		many[i] = map[string]any{"option_id": fmt.Sprintf("OM%d", i), "name": "o"}
	}
	bad("catalog.upsert_option_group", grp(map[string]any{"options": many}), 400)
	bad("catalog.upsert_option_group", grp(nil), 200)

	bad("catalog.copy_option_group", map[string]any{"source_group_id": "nope", "group_id": "GC"}, 400)
	bad("catalog.copy_option_group", map[string]any{"source_group_id": "GX", "group_id": "GX"}, 400)
	bad("catalog.copy_option_group", map[string]any{"source_group_id": "GX", "group_id": "GC", "name": "Salinan"}, 200)
	bad("catalog.copy_option_group", map[string]any{"source_group_id": "GX", "group_id": "GC"}, 409)
	bad("catalog.set_menu_active", map[string]any{"menu_id": "ghost", "active": false, "expected_version": 1}, 400)
}

// lama: TestWaveConcurrentSetMenuActiveOnlyOneWins
func TestConcurrentSetMenuActiveOnlyOneWins(t *testing.T) {
	app, admin, _ := qaGate(t)
	codes := make([]int, 6)
	gate(len(codes), func(i int) {
		codes[i], _ = act1(t, app, admin, "catalog.set_menu_active", map[string]any{"menu_id": "M1", "active": false, "expected_version": 1})
	})
	ok := 0
	for _, c := range codes {
		switch c {
		case 200:
			ok++
		case 409:
		default:
			t.Fatalf("codes = %v", codes)
		}
	}
	if ok != 1 {
		t.Fatalf("winners = %d: %v", ok, codes)
	}
	if v := count(t, `select version from menu_items where id='M1'`); v != 2 {
		t.Fatalf("version = %d", v)
	}
}

// lama: TestWave50ConcurrentSalesQueuedVisibleWithin2s
func TestFiftyConcurrentVerifiesQueuedVisibleWithin2s(t *testing.T) {
	app, _, cashier := qaGate(t)
	const n = 50
	for i := 0; i < n; i++ {
		if code, body := act1(t, app, cashier, "order.create_qris_sale", qaSale(fmt.Sprintf("s%d", i))); code != 200 {
			t.Fatalf("seed %d = %d %s", i, code, body)
		}
	}
	start := time.Now()
	codes := make([]int, n)
	gate(n, func(i int) {
		codes[i], _ = do(t, app, "POST", fmt.Sprintf("/api/v1/staff/orders/s%d/verify-qris", i), cashier,
			fmt.Sprintf(`{"provider_reference":"BULK-%d","receiving_account_key":"acct","amount_rp":%d}`, i, qaTotal))
	})
	code, body := do(t, app, "GET", "/api/v1/staff/orders?status=queued", cashier, "")
	elapsed := time.Since(start)
	for i, c := range codes {
		if c != 200 {
			t.Fatalf("verify %d = %d", i, c)
		}
	}
	if got := strings.Count(body, `"order_id"`); code != 200 || got != n {
		t.Fatalf("queued listed = %d (%d)", got, code)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("50 verify + queue read = %v > 2s", elapsed)
	}
	if k := count(t, `select count(distinct queue_number) from orders where queue_number between 1 and 50`); k != n {
		t.Fatalf("queue numbers = %d, want 1..50 gapless", k)
	}
	if k := count(t, `select count(*) from payments`); k != n {
		t.Fatalf("payments = %d", k)
	}
}

// lama: TestWaveVerifyQRISSameReferenceTwoOrdersAtOnce (loser stays awaiting_payment, one payment)
func TestSameReferenceTwoOrdersLoserStaysAwaitingPayment(t *testing.T) {
	app, _, cashier := qaGate(t)
	for _, id := range []string{"d1", "d2"} {
		act1(t, app, cashier, "order.create_qris_sale", qaSale(id))
	}
	codes := make([]int, 2)
	gate(2, func(i int) {
		codes[i], _ = do(t, app, "POST", "/api/v1/staff/orders/"+[]string{"d1", "d2"}[i]+"/verify-qris", cashier,
			fmt.Sprintf(`{"provider_reference":"SAMEREF","receiving_account_key":"acct","amount_rp":%d}`, qaTotal))
	})
	if !((codes[0] == 200 && codes[1] == 409) || (codes[0] == 409 && codes[1] == 200)) {
		t.Fatalf("codes = %v, want one 200 and one 409", codes)
	}
	if k := count(t, `select count(*) from payments`); k != 1 {
		t.Fatalf("payments = %d", k)
	}
	if k := count(t, `select count(*) from orders where order_status='awaiting_payment'`); k != 1 {
		t.Fatalf("loser must stay awaiting_payment, got %d", k)
	}
}

// lama: TestWaveTwoCashiersSameVersionConflict (through sync push, two tokens)
func TestTwoStaffSameVersionProductionOneWriter(t *testing.T) {
	app, admin, cashier := qaGate(t)
	act1(t, app, cashier, "order.create_qris_sale", qaSale("v1"))
	verifyQRIS(t, app, cashier, "v1", "VER-1", 0, 200)
	outcomes := make([]string, 2)
	gate(2, func(i int) {
		out, _ := push(t, app, []string{admin, cashier}[i], pushAction{ID: fmt.Sprintf("race-%d", i), Type: "work.record_production",
			Payload: `{"order_id":"v1","group_id":"WG1","quantity_delta":1,"expected_version":1}`})
		outcomes[i] = out[fmt.Sprintf("race-%d", i)]
	})
	acc := 0
	for _, o := range outcomes {
		if o == "accepted" {
			acc++
		} else if o != "conflict" && o != "rejected" {
			t.Fatalf("outcomes = %v", outcomes)
		}
	}
	if acc != 1 {
		t.Fatalf("outcomes = %v, exactly one writer must win", outcomes)
	}
	if k := count(t, `select completed_quantity from work_requirements where order_id='v1'`); k != 1 {
		t.Fatalf("produced = %d, lost update", k)
	}
}

// lama: TestWavePagingStableWhileRowsAreInserted
func TestPagingStableWhileRowsAreInserted(t *testing.T) {
	app, _, cashier := qaGate(t)
	addMove := func(id string) {
		body := fmt.Sprintf(`{"movement_id":%q,"account_id":"drawer","direction":"in","amount_rp":1000,"reason":"tambah"}`, id)
		if code, b := do(t, app, "POST", "/api/v1/staff/cash-movements", cashier, body); code != 201 {
			t.Fatalf("move %s = %d %s", id, code, b)
		}
	}
	for i := 0; i < 7; i++ {
		addMove(fmt.Sprintf("pre-%d", i))
	}
	walk := func(first, key, idKey string, between func()) map[string]bool {
		seen, path, page := map[string]bool{}, first, 0
		for path != "" {
			code, b := do(t, app, "GET", path, cashier, "")
			if code != 200 {
				t.Fatalf("page %s = %d %s", path, code, b)
			}
			d := dataOf(t, b)
			for _, e := range d["items"].([]any) {
				id := fmt.Sprint(e.(map[string]any)[idKey])
				if seen[id] {
					t.Fatalf("duplicate %s", id)
				}
				seen[id] = true
			}
			path = ""
			if next, ok := d["next_cursor"].(string); ok {
				path = first + "&cursor=" + url.QueryEscape(next)
			}
			if page++; page == 1 {
				between()
			}
		}
		return seen
	}
	seen := walk("/api/v1/staff/cash-movements?account_id=drawer&limit=3", "items", "movement_id", func() {
		addMove("during-1") // newer than everything seen: must not shift later pages
		addMove("during-2")
	})
	for i := 0; i < 7; i++ {
		if !seen[fmt.Sprintf("pre-%d", i)] {
			t.Fatalf("pre-%d lost by paging", i)
		}
	}
	// transactions: cash sales added between pages
	pushSale := func(i int) {
		id := fmt.Sprintf("tp%d", i)
		out, _ := push(t, app, cashier, pushAction{ID: id, Type: "order.record_cash_sale",
			Payload: fmt.Sprintf(`{"order_id":%q,"service_type":"dine_in","items":[{"item_id":"i%d","menu_id":"M1","quantity":1}],"accepted_total_rp":22000,"cash_tendered_rp":50000}`, id, i)})
		if out[id] != "accepted" {
			t.Fatalf("push %s = %v", id, out)
		}
	}
	for i := 0; i < 5; i++ {
		pushSale(i)
	}
	seen = walk("/api/v1/staff/transactions?limit=2", "items", "order_id", func() { pushSale(10); pushSale(11) })
	for i := 0; i < 5; i++ {
		if !seen[fmt.Sprintf("tp%d", i)] {
			t.Fatalf("tp%d lost by paging: %v", i, seen)
		}
	}
}

// lama: TestQAClosingBlocksNewButKeepsRunning
func TestCloseWithActiveOrderIs409ButClosingCheckReports(t *testing.T) {
	app, admin, cashier := qaGate(t)
	s, _ := qaWebOrder(t, app, "ca1")
	claim(t, app, s, "ca1")
	if code, b := do(t, app, "GET", "/api/v1/staff/operational-sessions/qa-gate/closing-check", cashier, ""); code != 200 {
		t.Fatalf("closing-check: %d %s", code, b)
	}
	if code, b := do(t, app, "POST", "/api/v1/staff/operational-sessions/qa-gate/close", admin, `{}`); code != 409 {
		t.Fatalf("close with active order: %d %s (want 409)", code, b)
	}
}

// lama: TestQAForeignOrderAccessDenied
func TestForeignOrderAccessDenied(t *testing.T) {
	app, _, _ := qaGate(t)
	qaWebOrder(t, app, "fo1")
	if code, b := do(t, app, "GET", "/api/v1/customer/orders/fo1", "", ""); code != 401 && code != 404 {
		t.Fatalf("no cookie: %d %s (want 401/404)", code, b)
	}
	other := openT1(t, app)
	if code, b := guest(t, app, other, "GET", "/api/v1/customer/orders/fo1", "", ""); code != 403 && code != 404 {
		t.Fatalf("other session: %d %s (want 403/404)", code, b)
	}
}

// lama: TestM8AcceptanceCustomerLabel
func TestCustomerLabelRequiredAndShownInQueueHistoryReceipt(t *testing.T) {
	app, _, cashier := qaGate(t)
	noLabel := qaSale("m8-noq")
	delete(noLabel, "customer_label")
	if code, b := act1(t, app, cashier, "order.create_qris_sale", noLabel); code != 400 || !strings.Contains(b, "INVALID_CUSTOMER_LABEL") {
		t.Fatalf("qris no label = %d %s", code, b)
	}
	if code, b := act1(t, app, cashier, "order.create_qris_sale", qaSale("m8-q")); code != 200 {
		t.Fatalf("qris label = %d %s", code, b)
	}
	verifyQRIS(t, app, cashier, "m8-q", "M8-REF-1", qaTotal, 200)
	cash := func(id, field string) string {
		out, _ := push(t, app, cashier, pushAction{ID: "a-" + id, Type: "order.record_cash_sale",
			Payload: fmt.Sprintf(`{%s"order_id":%q,"service_type":"takeaway","items":[{"item_id":"i1","menu_id":"M1","quantity":1}],"accepted_total_rp":24000,"cash_tendered_rp":50000}`, field, id)})
		return out["a-"+id]
	}
	if o := cash("m8-blank", `"customer_label":"   ",`); o != "rejected" {
		t.Fatalf("cash blank = %s", o)
	}
	if o := cash("m8-long", fmt.Sprintf(`"customer_label":%q,`, strings.Repeat("x", 61))); o != "rejected" {
		t.Fatalf("cash 61 = %s", o)
	}
	if o := cash("m8-c", `"customer_label":"Sari",`); o != "accepted" {
		t.Fatalf("cash label = %s", o)
	}
	code, b := do(t, app, "GET", "/api/v1/staff/orders?status=queued", cashier, "")
	found := false
	if code == 200 {
		for _, it := range dataOf(t, b)["items"].([]any) {
			if m := it.(map[string]any); m["order_id"] == "m8-c" && m["customer_label"] == "Sari" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("queue lacks label: %d %s", code, b)
	}
	for term, id := range map[string]string{"budi": "m8-q", "sari": "m8-c"} {
		_, out := do(t, app, "GET", "/api/v1/staff/transactions?q="+term, cashier, "")
		items := dataOf(t, out)["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["order_id"] != id {
			t.Fatalf("search %q = %v", term, items)
		}
	}
	for id, want := range map[string]string{"m8-q": "Budi", "m8-c": "Sari"} {
		c, out := do(t, app, "GET", "/api/v1/staff/orders/"+orderCode(t, id), cashier, "")
		if c != 200 || dataOf(t, out)["customer_label"] != want {
			t.Fatalf("receipt order %s = %d %s", id, c, out)
		}
	}
}

func instructionsOf(t *testing.T, body string) (merchant, qrURL string) {
	t.Helper()
	pay, _ := dataOf(t, body)["payment_instructions"].(map[string]any)
	merchant, _ = pay["merchant_name"].(string)
	qrURL, _ = pay["qr_url"].(string)
	return
}

// lama: TestM8AcceptanceQRISImage (the part that moved here from branding: customer order + payment instructions)
func TestQRISImageFollowsNewestUploadForNewOrdersOnly(t *testing.T) {
	t.Setenv("QRIS_MERCHANT_NAME", "")
	t.Setenv("QRIS_IMAGE_FILE", "")
	app, admin, cashier := qaGate(t)
	red, blue := photo(t, 300, 300, color.RGBA{200, 0, 0, 255}), photo(t, 320, 320, color.RGBA{0, 0, 200, 255})
	if code, _ := qrisPost(t, app, cashier, "Kafe", red); code != 403 {
		t.Fatalf("kasir upload = %d", code)
	}
	if n := count(t, `select count(*) from qris_settings`); n != 0 {
		t.Fatal("kasir upload created a setting")
	}
	if code, b := qrisPost(t, app, admin, "Kafe Satu", red); code != 200 {
		t.Fatalf("upload 1 = %d %s", code, b)
	}
	_, b1 := qaWebOrder(t, app, "m8-w1")
	if m, u := instructionsOf(t, b1); m != "Kafe Satu" || u != qrisImagePath {
		t.Fatalf("order1 instructions = %s", b1)
	}
	c1, _, img1 := guestGet(t, app, qrisImagePath)
	if c1 != 200 || len(img1) == 0 {
		t.Fatalf("image1 = %d", c1)
	}
	var before, after string
	if err := db.Raw(`select row(o.*)::text from orders o where id='m8-w1'`).Scan(&before).Error; err != nil {
		t.Fatal(err)
	}
	if code, b := qrisPost(t, app, admin, "Kafe Dua", blue); code != 200 {
		t.Fatalf("upload 2 = %d %s", code, b)
	}
	_, b2 := qaWebOrder(t, app, "m8-w2")
	if m, _ := instructionsOf(t, b2); m != "Kafe Dua" {
		t.Fatalf("order2 instructions = %s", b2)
	}
	c2, _, img2 := guestGet(t, app, qrisImagePath)
	if c2 != 200 || bytes.Equal(img1, img2) {
		t.Fatal("new order must be served the newest image")
	}
	if err := db.Raw(`select row(o.*)::text from orders o where id='m8-w1'`).Scan(&after).Error; err != nil || after != before {
		t.Fatalf("old order row changed:\n%s\n%s", before, after)
	}
	if n := count(t, `select count(*) from audit_log where action='settings.set_qris' and actor_id='admin'`); n != 2 {
		t.Fatalf("audit = %d", n)
	}
}

// lama: TestM8AcceptanceTableOrderChangeFeed
func TestTableOrderChangeFeedCarriesNotificationFields(t *testing.T) {
	app, _, cashier := qaGate(t)
	s, _ := qaWebOrder(t, app, "m8-n1")
	pull := func() map[string]any {
		code, b := do(t, app, "GET", "/api/v1/sync/changes", cashier, "")
		if code != 200 {
			t.Fatalf("changes = %d %s", code, b)
		}
		var last map[string]any
		for _, c := range dataOf(t, b)["changes"].([]any) {
			if m := c.(map[string]any); m["type"] == "order.upsert" && m["entity_id"] == "m8-n1" {
				last, _ = m["data"].(map[string]any)
			}
		}
		if last == nil {
			t.Fatalf("no order.upsert for m8-n1: %s", b)
		}
		return last
	}
	last := pull()
	tbl, _ := last["table"].(map[string]any)
	if last["source"] != "table" || tbl["name"] != "Meja 1" || last["order_id"] != "m8-n1" || last["order_code"] == "" ||
		last["service_type"] != "dine_in" || last["payment_status"] != "unpaid" || last["order_status"] != "awaiting_payment" {
		t.Fatalf("payload = %v", last)
	}
	if v, ok := last["queue_number"]; !ok || v != nil {
		t.Fatalf("unpaid order: queue_number key must exist and be null: %v", last)
	}
	if code, _ := claim(t, app, s, "m8-n1"); code != 200 {
		t.Fatalf("claim = %d", code)
	}
	verifyQRIS(t, app, cashier, "m8-n1", "M8-REF-N1", 22000, 200)
	last = pull()
	if last["source"] != "table" || last["queue_number"] == nil || last["payment_status"] != "verified" {
		t.Fatalf("after verify payload = %v", last)
	}
	if n := count(t, `select count(*) from change_log where operation='order.upsert' and entity_id='m8-n1' and payload->>'source'='table'`); n < 2 {
		t.Fatalf("change_log source=table rows = %d", n)
	}
}

// lama: TestStaffActionRoleMatrix (the old matrix of /staff/actions types; the old test scanned server.go for them)
func TestStaffActionRoleMatrix(t *testing.T) {
	matrix := map[string]bool{ // true = cashier allowed
		"session.open": true, "session.stop_orders": true, "session.resume_orders": true, "session.close": true,
		"reserve.release": true, "reserve.confirm": true, "order.create_qris_sale": true, "menu.set_availability": true,
		"cash.create_account": false, "sync.resolve_quarantine": false, "catalog.set_menu_active": false, "catalog.copy_option_group": false,
		"catalog.upsert_category": false, "catalog.upsert_work_group": false, "catalog.upsert_menu": false,
		"catalog.upsert_option_group": false, "table.set_active": false, "table.regenerate_qr": false,
		"table.upsert": false, "settings.update_rounding": false, "group.ticket_update": false,
	}
	app, admin, cashier := qaApp(t)
	for typ, allowed := range matrix {
		if code, _ := act(t, app, "", "anon-"+typ, typ, `{}`); code != 401 {
			t.Errorf("%s anon = %d", typ, code)
		}
		code, body := act(t, app, cashier, "c-"+typ, typ, `{}`)
		if allowed && code == 403 || !allowed && code != 403 {
			t.Errorf("%s cashier = %d (allowed=%v) %s", typ, code, allowed, body)
		}
		if code, body := act(t, app, admin, "a-"+typ, typ, `{}`); code == 403 || code == 401 {
			t.Errorf("%s admin = %d %s", typ, code, body)
		}
	}
	if code, _ := act(t, app, cashier, "mu", "made.up_type", `{}`); code != 403 {
		t.Errorf("unknown type for cashier = %d", code)
	}
}

// lama: TestCashierCannotUpdateRounding
func TestCashierCannotUpdateRoundingAction(t *testing.T) {
	app, admin, cashier := qaApp(t)
	p := `{"cash_rounding_mode":"none","rounding_multiple_rp":0,"takeaway_fee_rp":9999,"expected_revision":1}`
	if code, body := act(t, app, cashier, "r1", "settings.update_rounding", p); code != 403 {
		t.Fatalf("cashier = %d %s", code, body)
	}
	if code, body := act(t, app, admin, "r2", "settings.update_rounding", p); code == 403 {
		t.Fatalf("admin = %d %s", code, body)
	}
}

// lama: TestTableTokenNeverPersistedAndReplayWorks
func TestTableTokenNeverPersistedAndReplayWorks(t *testing.T) {
	app, admin, _ := qaApp(t)
	if list := tablesOf(t, app, admin); len(list) != 1 {
		t.Fatal(list)
	}
	payload := `{"table_id":"T1","expected_version":1}`
	code, body := act(t, app, admin, "regen-1", "table.regenerate_qr", payload)
	if code != 200 || !strings.Contains(body, "qr_url") {
		t.Fatalf("regen = %d %s", code, body)
	}
	token := qrToken(t, tablesOf(t, app, admin)[0]["qr_url"])
	if len(token) < 20 {
		t.Fatal(token)
	}
	dupCode, dup := act(t, app, admin, "regen-1", "table.regenerate_qr", payload)
	if dupCode != 200 || strings.Contains(dup, token) || !strings.Contains(dup, `"version":2`) {
		t.Fatalf("replay = %d %s", dupCode, dup)
	}
	// the live reply of table.set_active carries the raw code too.
	if code, b := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "T1", "active": true, "expected_version": 2}); code != 200 || !strings.Contains(b, token) {
		t.Fatalf("set_active = %d %s", code, b)
	}
	for _, q := range []string{
		`select coalesce(string_agg(payload::text,' '),'') from change_log`,
		`select coalesce(string_agg(response::text,' '),'') from processed_actions`,
		`select coalesce(string_agg(metadata::text,' '),'') from audit_log`,
	} {
		var all string
		if err := db.Raw(q).Scan(&all).Error; err != nil {
			t.Fatal(err)
		}
		if strings.Contains(all, token) || strings.Contains(all, "TOKEN1") || strings.Contains(all, "qr_url") {
			t.Fatalf("secret leaked by %s: %.300s", q, all)
		}
	}
}

// lama: TestReceiptRejectsInvisibleFormatAndHonours58mm
func TestReceiptRejectsInvisibleFormatAndHonours58mm(t *testing.T) {
	app, admin, _ := qaApp(t)
	for i, patch := range []map[string]any{
		{"cafe_name": "Ka\u200bfe"}, {"cafe_name": "Kafe\u202e"}, {"address": "Jl\u2066 1"}, {"footer": "x\ufeffy"},
		{"paper_mm": 58, "cafe_name": strings.Repeat("a", 33)}, {"paper_mm": 58, "address": "ok\n" + strings.Repeat("a", 33)},
	} {
		if code, body := putTemplate(t, app, admin, patch); code != 400 {
			t.Fatalf("bad[%d] %v = %d %s", i, patch, code, body)
		}
	}
	if code, body := putTemplate(t, app, admin, map[string]any{"paper_mm": 58, "cafe_name": strings.Repeat("a", 32), "address": strings.Repeat("b", 32), "footer": strings.Repeat("c", 200)}); code != 200 {
		t.Fatalf("58mm at limit = %d %s", code, body)
	}
	if code, body := putTemplate(t, app, admin, map[string]any{"expected_revision": 1, "paper_mm": 80, "cafe_name": strings.Repeat("a", 40), "address": strings.Repeat("b", 40)}); code != 200 {
		t.Fatalf("80mm at limit = %d %s", code, body)
	}
}

// lama: TestQRISBadMerchantLeavesNoOrphanMedia
func TestQRISBadMerchantLeavesNoOrphanMedia(t *testing.T) {
	app, admin, _ := qaApp(t)
	img := photo(t, 300, 300, color.RGBA{10, 20, 200, 255})
	before := count(t, `select count(*) from media_objects`)
	for _, name := range []string{"", strings.Repeat("a", 61), "bad\x00name"} {
		if code, body := multipartPost(t, app, "/api/v1/staff/settings/qris", admin, [][2]string{{"merchant_name", name}}, "file", img); code != 400 {
			t.Fatalf("name %q = %d %s", name, code, body)
		}
	}
	if got := count(t, `select count(*) from media_objects`); got != before {
		t.Fatalf("orphan media: %d -> %d", before, got)
	}
}

// lama: TestQAClaimAfterPaidRejected
func TestClaimAfterPaidRejected(t *testing.T) {
	app, _, cashier := qaGate(t)
	s, _ := qaWebOrder(t, app, "cp1")
	if code, b := claim(t, app, s, "cp1"); code != 200 {
		t.Fatalf("claim: %d %s", code, b)
	}
	verifyQRIS(t, app, cashier, "cp1", "QRIS-W1", 0, 200)
	if code, b := claim(t, app, s, "cp1"); code == 200 {
		t.Fatalf("claim after paid accepted: %s", b)
	}
}

// lama: TestQAConcurrentVerifySingleQueue (customer order path: claim, then 8 verifies at once)
func TestConcurrentVerifyOfClaimedWebOrderSingleWinner(t *testing.T) {
	app, _, cashier := qaGate(t)
	s, _ := qaWebOrder(t, app, "cv1")
	if code, b := claim(t, app, s, "cv1"); code != 200 {
		t.Fatalf("claim: %d %s", code, b)
	}
	codes := make([]int, 8)
	gate(8, func(i int) {
		codes[i], _ = do(t, app, "POST", "/api/v1/staff/orders/cv1/verify-qris", cashier,
			fmt.Sprintf(`{"provider_reference":"QRIS-C-%d","amount_rp":22000}`, i))
	})
	ok := 0
	for _, c := range codes {
		if c == 200 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("concurrent verify: wins=%d want exactly 1: %v", ok, codes)
	}
}

// lama: TestQARevokedAccountRejected
func TestRevokedAccountTokenAndLoginRejected(t *testing.T) {
	app := newApp(t)
	token := login(t, app, "cashier")
	deactivate(t, "cashier")
	if code, _ := do(t, app, "GET", "/api/v1/staff/cash-accounts", token, ""); code != 401 {
		t.Fatalf("token of deactivated account = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("cashier", testPassword)); code == 200 {
		t.Fatal("login of deactivated account accepted")
	}
}

// lama: TestLoginRateLimitAndRoles
func TestLoginLockedAfterFiveWrongAndCashierCannotEditCatalog(t *testing.T) {
	app := newApp(t)
	cashier := login(t, app, "cashier")
	for i := 0; i < 5; i++ {
		if code, _ := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("admin", "wrong")); code != 401 {
			t.Fatalf("failure %d status %d", i, code)
		}
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("admin", testPassword)); code != 429 {
		t.Fatalf("locked status %d", code)
	}
	if code, _ := act1(t, app, cashier, "catalog.upsert_category", map[string]any{"category_id": "a", "name": "A", "active": true, "version": 0}); code != 403 {
		t.Fatalf("cashier catalog status %d", code)
	}
}

// lama: TestM8AcceptanceTableQR
func TestTableQRFlowActivateRegenerateAndCashier403(t *testing.T) {
	app, admin, cashier := qaApp(t)
	list := tablesOf(t, app, admin)
	if len(list) != 1 || list[0]["id"] != "T1" || qrToken(t, list[0]["qr_url"]) != "TOKEN1" {
		t.Fatalf("list = %v", list)
	}
	if code, b := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "T1", "active": false, "expected_version": 1}); code != 200 {
		t.Fatalf("deactivate = %d %s", code, b)
	}
	if code, _ := do(t, app, "POST", "/api/v1/customer/sessions", "", `{"table_id":"T1"}`); tableCtx(t, app, "TOKEN1") != 404 || code != 404 {
		t.Fatalf("inactive: ctx/session must be 404, session=%d", code)
	}
	if code, b := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "T1", "active": true, "expected_version": 2}); code != 200 || tableCtx(t, app, "TOKEN1") != 200 {
		t.Fatalf("reactivate = %d %s", code, b)
	}
	code, body := act1(t, app, admin, "table.regenerate_qr", map[string]any{"table_id": "T1", "expected_version": 3})
	if code != 200 {
		t.Fatalf("regenerate = %d %s", code, body)
	}
	fresh := qrToken(t, dataOf(t, body)["qr_url"])
	if fresh == "TOKEN1" || tableCtx(t, app, "TOKEN1") != 404 || tableCtx(t, app, fresh) != 200 {
		t.Fatal("old QR must be 404, new 200")
	}
	v := tablesOf(t, app, cashier)[0]["version"]
	for typ, p := range map[string]map[string]any{
		"table.set_active":    {"table_id": "T1", "active": false, "expected_version": 4},
		"table.regenerate_qr": {"table_id": "T1", "expected_version": 4},
		"table.upsert":        {"table_id": "T9", "name": "X", "code": "X9", "active": true},
	} {
		if code, b := act1(t, app, cashier, typ, p); code != 403 {
			t.Fatalf("cashier %s = %d %s, want 403", typ, code, b)
		}
	}
	if tablesOf(t, app, admin)[0]["version"] != v || tableCtx(t, app, fresh) != 200 {
		t.Fatal("cashier attempt changed the table")
	}
	if n := count(t, `select count(*) from audit_log where action in ('table.set_active','table.regenerate_qr') and actor_role='admin'`); n != 3 {
		t.Fatalf("audit = %d, want 3", n)
	}
}

// lama: TestM8AcceptanceReceiptTemplate
func TestReceiptTemplateAdminPutBothRolesGetStaleAndAudit(t *testing.T) {
	app, admin, cashier := qaApp(t)
	if code, _ := putTemplate(t, app, cashier, nil); code != 403 {
		t.Fatalf("cashier put = %d", code)
	}
	if code, b := putTemplate(t, app, admin, map[string]any{"cafe_name": "Kujie Satu", "paper_mm": 80}); code != 200 || !strings.Contains(b, `"revision":1`) {
		t.Fatalf("put 1 = %d %s", code, b)
	}
	for _, tok := range []string{admin, cashier} {
		_, got := do(t, app, "GET", "/api/v1/staff/settings/receipt-template", tok, "")
		if !strings.Contains(got, `"cafe_name":"Kujie Satu"`) || !strings.Contains(got, `"paper_mm":80`) {
			t.Fatalf("get = %s", got)
		}
	}
	if code, b := putTemplate(t, app, admin, map[string]any{"expected_revision": 0}); code != 409 || !strings.Contains(b, "REVISION_CONFLICT") {
		t.Fatalf("stale = %d %s", code, b)
	}
	if code, b := putTemplate(t, app, admin, map[string]any{"expected_revision": 1, "cafe_name": "Kujie Dua", "paper_mm": 58}); code != 200 {
		t.Fatalf("put 2 = %d %s", code, b)
	}
	_, got := do(t, app, "GET", "/api/v1/staff/settings/receipt-template", cashier, "")
	if !strings.Contains(got, `"cafe_name":"Kujie Dua"`) || !strings.Contains(got, `"paper_mm":58`) {
		t.Fatalf("get after = %s", got)
	}
	if n := count(t, `select count(*) from audit_log where action='settings.update_receipt_template' and actor_id='admin'`); n != 2 {
		t.Fatalf("audit = %d", n)
	}
}

// lama: TestPublicBaseIgnoresForwardedHeadersAndHost (baseFor -> config.publicBase, read through GET /staff/tables; Host "evil.com/x?y" never reaches the handler over HTTP (404 at the request line), so an empty Host is the malformed host here)
func TestPublicBaseIgnoresForwardedHeadersAndHost(t *testing.T) {
	_, admin, _ := qaApp(t)
	for _, key := range []string{"app.env", "web.public_base_url"} {
		old := viperConfig.Get(key)
		t.Cleanup(func() { viperConfig.Set(key, old) })
	}
	qrURL := func(env, base, host string) any {
		viperConfig.Set("app.env", env)
		viperConfig.Set("web.public_base_url", base)
		res := request(t, buildApp(), "GET", "/api/v1/staff/tables", admin, "", func(r *http.Request) {
			r.Header.Set("X-Forwarded-Proto", "https")
			r.Host = host
		})
		defer res.Body.Close()
		var out struct {
			Data struct {
				Tables []map[string]any `json:"tables"`
			} `json:"data"`
		}
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != 200 || len(out.Data.Tables) != 1 {
			b, _ := io.ReadAll(res.Body)
			t.Fatalf("tables(%s %q) = %d %v %s", env, host, res.StatusCode, err, b)
		}
		return out.Data.Tables[0]["qr_url"]
	}
	if got, _ := qrURL("development", "", "kafe.test").(string); !strings.HasPrefix(got, "http://kafe.test/#/t/") {
		t.Fatalf("dev base = %q", got)
	}
	if got := qrURL("development", "", ""); got != nil {
		t.Fatalf("bad host = %v", got)
	}
	if got := qrURL("production", "", "kafe.test"); got != nil {
		t.Fatalf("prod without base = %v", got)
	}
	if got, _ := qrURL("production", "https://kafe.example.com", "").(string); !strings.HasPrefix(got, "https://kafe.example.com/#/t/") {
		t.Fatalf("configured = %q", got)
	}
}
