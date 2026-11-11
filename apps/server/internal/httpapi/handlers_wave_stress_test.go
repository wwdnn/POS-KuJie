package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// Audit wave parity: happy, validation and stress paths. Concurrency uses a
// start gate (closed channel) so goroutines collide without sleeps.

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

func TestWaveCatalogValidationAndCopy(t *testing.T) {
	h, _, admin, _ := qrisFixture(t)
	bad := func(typ string, p map[string]any, want int) {
		t.Helper()
		if code, body := qaAction(t, h, admin, typ, p); code != want {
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

	// copy: unknown source, same id, target exists, options get fresh ids
	bad("catalog.copy_option_group", map[string]any{"source_group_id": "nope", "group_id": "GC"}, 400)
	bad("catalog.copy_option_group", map[string]any{"source_group_id": "GX", "group_id": "GX"}, 400)
	bad("catalog.copy_option_group", map[string]any{"source_group_id": "GX", "group_id": "GC", "name": "Salinan"}, 200)
	bad("catalog.copy_option_group", map[string]any{"source_group_id": "GX", "group_id": "GC"}, 409)
	bad("catalog.set_menu_active", map[string]any{"menu_id": "ghost", "active": false, "expected_version": 1}, 400)
}

func TestWaveConcurrentSetMenuActiveOnlyOneWins(t *testing.T) {
	h, pool, admin, _ := qrisFixture(t)
	cashier2 := admin // two admin tablets, same stale version
	codes := make([]int, 6)
	gate(len(codes), func(i int) {
		codes[i], _ = qaAction(t, h, cashier2, "catalog.set_menu_active", map[string]any{"menu_id": "M1", "active": false, "expected_version": 1})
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
	if v := count(t, pool, `select version from menu_items where id='M1'`); v != 2 {
		t.Fatalf("version = %d", v)
	}
}

func TestWaveResumeOrdersIdempotentAndGuarded(t *testing.T) {
	h, _, admin, cashier := qrisFixture(t)
	if code, _ := qaAction(t, h, admin, "session.stop_orders", map[string]any{"session_id": "qa-gate", "expected_version": 1}); code != 200 {
		t.Fatal("stop")
	}
	if code, _ := qaAction(t, h, cashier, "session.resume_orders", map[string]any{"session_id": "qa-gate", "expected_version": 2}); code != 200 && code != 403 {
		t.Fatalf("cashier resume = %d", code)
	}
	// resend of the same resume (lost reply) never errors
	if code, body := qaAction(t, h, admin, "session.resume_orders", map[string]any{"session_id": "qa-gate", "expected_version": 2}); code != 200 {
		t.Fatalf("resume again = %d %s", code, body)
	}
	if code, _ := qaAction(t, h, admin, "session.resume_orders", map[string]any{"session_id": "ghost", "expected_version": 1}); code < 400 {
		t.Fatalf("ghost session = %d", code)
	}
}

func makeReserve(t *testing.T, h http.Handler, execSQL func(string), cashier, id string) {
	t.Helper()
	if code, body := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale(id, qrisSaleTotal)); code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	execSQL(fmt.Sprintf(`update orders set service_type='reserve', order_status='reserve_paid', queue_number=null, payment_status='paid' where id='%s'`, id))
}

func TestWaveReserveReleaseRaceAndGuards(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	exec := func(q string) {
		if _, err := pool.Exec(context.Background(), q); err != nil {
			t.Fatal(err)
		}
	}
	makeReserve(t, h, exec, cashier, "rr1")
	var version int64
	_ = pool.QueryRow(context.Background(), `select version from orders where id='rr1'`).Scan(&version)
	codes := make([]int, 2)
	gate(2, func(i int) {
		tok := []string{admin, cashier}[i]
		codes[i], _ = qaAction(t, h, tok, "reserve.release", map[string]any{"order_id": "rr1", "expected_version": version})
	})
	if codes[0] != 200 || codes[1] != 200 {
		t.Fatalf("simultaneous release = %v (loser must see the released order, not an error)", codes)
	}
	if n := count(t, pool, `select count(*) from work_requirements where order_id='rr1'`); n != 1 {
		t.Fatalf("work requirements = %d", n)
	}
	if n := count(t, pool, `select count(*) from orders where queue_number is not null`); n != 1 {
		t.Fatalf("queue numbers = %d", n)
	}
	if n := count(t, pool, `select version from orders where id='rr1'`); int64(n) != version+1 {
		t.Fatalf("version = %d want %d", n, version+1)
	}
	// not a reserve order / unknown order
	if code, _ := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("plain", qrisSaleTotal)); code != 200 {
		t.Fatal("seed")
	}
	if code, _ := qaAction(t, h, cashier, "reserve.release", map[string]any{"order_id": "plain", "expected_version": 1}); code < 400 {
		t.Fatalf("release of non-reserve = %d", code)
	}
	if code, _ := qaAction(t, h, cashier, "reserve.release", map[string]any{"order_id": "ghost", "expected_version": 1}); code < 400 {
		t.Fatalf("release of unknown = %d", code)
	}
	// many reserves released at once get distinct queue numbers
	for i := 0; i < 8; i++ {
		makeReserve(t, h, exec, cashier, fmt.Sprintf("rm%d", i))
	}
	gate(8, func(i int) {
		id := fmt.Sprintf("rm%d", i)
		var v int64
		_ = pool.QueryRow(context.Background(), `select version from orders where id=$1`, id).Scan(&v)
		if code, body := qaAction(t, h, cashier, "reserve.release", map[string]any{"order_id": id, "expected_version": v}); code != 200 {
			t.Errorf("release %s = %d %s", id, code, body)
		}
	})
	if n := count(t, pool, `select count(distinct queue_number) from orders where id like 'rm%' and queue_number is not null`); n != 8 {
		t.Fatalf("distinct queue numbers = %d", n)
	}
}

func TestWaveCashAccountValidationAndRecapRunningOpening(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	for name, p := range map[string]map[string]any{
		"empty id":    {"cash_account_id": "", "name": "A", "kind": "bank"},
		"empty name":  {"cash_account_id": "a", "name": "", "kind": "bank"},
		"long name":   {"cash_account_id": "a", "name": strings.Repeat("n", 101), "kind": "bank"},
		"negative":    {"cash_account_id": "a", "name": "A", "kind": "bank", "opening_rp": -1},
		"drawer kind": {"cash_account_id": "a", "name": "A", "kind": "drawer"},
	} {
		if code, _ := qaAction(t, h, admin, "cash.create_account", p); code != 400 {
			t.Fatalf("%s = %d", name, code)
		}
	}
	// zero opening writes no ledger row; positive writes exactly one
	if code, _ := qaAction(t, h, admin, "cash.create_account", map[string]any{"cash_account_id": "dana", "name": "Dana", "kind": "wallet"}); code != 200 {
		t.Fatal("dana")
	}
	if code, _ := qaAction(t, h, admin, "cash.create_account", map[string]any{"cash_account_id": "bca", "name": "BCA", "kind": "bank", "opening_rp": 50000}); code != 200 {
		t.Fatal("bca")
	}
	if n := count(t, pool, `select count(*) from cash_ledger_entries where cash_account_id='dana'`); n != 0 {
		t.Fatalf("dana ledger = %d", n)
	}
	// a failed duplicate must not add a second opening row
	qaAction(t, h, admin, "cash.create_account", map[string]any{"cash_account_id": "bca", "name": "BCA", "kind": "bank", "opening_rp": 70000})
	if n := count(t, pool, `select count(*) from cash_ledger_entries where cash_account_id='bca'`); n != 1 {
		t.Fatalf("bca ledger = %d", n)
	}

	recap := func(q string, token string) (int, map[string]any) {
		rec := doRequest(t, h, "GET", "/api/v1/staff/cash-recap?"+q, token, "")
		if rec.Code != 200 {
			return rec.Code, nil
		}
		return 200, parityJSON(t, rec.Body.String())
	}
	account := func(d map[string]any, id string) map[string]any {
		for _, a := range d["accounts"].([]any) {
			if m := a.(map[string]any); m["account_id"] == id {
				return m
			}
		}
		t.Fatalf("account %s missing in %v", id, d)
		return nil
	}
	now := time.Now().UTC()
	win := func(from, to time.Time) string {
		return "from=" + url.QueryEscape(from.Format(time.RFC3339)) + "&to=" + url.QueryEscape(to.Format(time.RFC3339))
	}
	code, d := recap(win(now.Add(-time.Hour), now.Add(time.Hour)), admin)
	if code != 200 || account(d, "bca")["opening_rp"].(float64) != 50000 || account(d, "bca")["expected_rp"].(float64) != 50000 || account(d, "bca")["in_rp"].(float64) != 0 {
		t.Fatalf("opening inside period: %v", d)
	}
	// move the opening 10 days back: it becomes the running balance before From
	if _, err := pool.Exec(context.Background(), `update cash_ledger_entries set occurred_at=now()-interval '10 days' where cash_account_id='bca'`); err != nil {
		t.Fatal(err)
	}
	code, d = recap(win(now.Add(-time.Hour), now.Add(time.Hour)), admin)
	if code != 200 || account(d, "bca")["opening_rp"].(float64) != 50000 || account(d, "bca")["in_rp"].(float64) != 0 || account(d, "bca")["movement_count"].(float64) != 0 {
		t.Fatalf("running opening: %v", account(d, "bca"))
	}
	// range that contains it: opening counted once (as float), not twice
	code, d = recap(win(now.AddDate(0, 0, -11), now.Add(time.Hour)), admin)
	if code != 200 || account(d, "bca")["opening_rp"].(float64) != 50000 || account(d, "bca")["expected_rp"].(float64) != 50000 {
		t.Fatalf("opening once: %v", account(d, "bca"))
	}
	// span limits: 366 days ok, 367 rejected, reversed/empty rejected, junk rejected
	for q, want := range map[string]int{
		"from=2026-01-01&to=2027-01-01": 200, // 366 days inclusive of end day => 366d span
		"from=2026-01-01&to=2027-01-02": 400,
		"from=2026-02-01&to=2026-01-01": 400,
		"from=2026-01-01":               400,
		"from=abc&to=def":               400,
		"":                              400,
	} {
		if code, _ := recap(q, admin); code != want {
			t.Fatalf("recap %q = %d want %d", q, code, want)
		}
	}
	// cashier: own session only, never a range or someone else's session
	if code, d := recap("", cashier); code != 200 || d["operational_session_id"] != "qa-gate" {
		t.Fatalf("cashier own = %d %v", code, d)
	}
	if code, _ := recap("session_id=other", cashier); code != 403 {
		t.Fatalf("cashier other session = %d", code)
	}
	if code, d := recap("session_id=qa-gate", admin); code != 200 || account(d, "drawer")["opening_rp"].(float64) != 100000 {
		t.Fatalf("admin session recap = %d %v", code, d)
	}
	if rec := doRequest(t, h, "GET", "/api/v1/staff/cash-recap", "", ""); rec.Code != 401 {
		t.Fatalf("anon = %d", rec.Code)
	}
}

func TestWave50ConcurrentSalesQueuedVisibleWithin2s(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	const n = 50
	for i := 0; i < n; i++ {
		if code, body := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale(fmt.Sprintf("s%d", i), qrisSaleTotal)); code != 200 {
			t.Fatalf("seed %d = %d %s", i, code, body)
		}
	}
	start := time.Now()
	codes := make([]int, n)
	gate(n, func(i int) {
		codes[i] = qrisVerify(t, h, cashier, fmt.Sprintf("s%d", i), fmt.Sprintf("BULK-%d", i), qrisSaleTotal).Code
	})
	rec := doRequest(t, h, "GET", "/api/v1/staff/orders?status=queued", cashier, "")
	elapsed := time.Since(start)
	for i, c := range codes {
		if c != 200 {
			t.Fatalf("verify %d = %d", i, c)
		}
	}
	if got := strings.Count(rec.Body.String(), `"order_id"`); rec.Code != 200 || got != n {
		t.Fatalf("queued listed = %d (%d)", got, rec.Code)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("50 verify + queue read = %v > 2s", elapsed)
	}
	if k := count(t, pool, `select count(distinct queue_number) from orders where queue_number between 1 and 50`); k != n {
		t.Fatalf("queue numbers = %d, want 1..50 gapless", k)
	}
	if k := count(t, pool, `select count(*) from payments`); k != n {
		t.Fatalf("payments = %d", k)
	}
}

func TestWaveVerifyQRISSameReferenceTwoOrdersAtOnce(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	for _, id := range []string{"d1", "d2"} {
		qaAction(t, h, cashier, "order.create_qris_sale", qrisSale(id, qrisSaleTotal))
	}
	codes := make([]int, 2)
	gate(2, func(i int) {
		codes[i] = qrisVerify(t, h, cashier, []string{"d1", "d2"}[i], "SAMEREF", qrisSaleTotal).Code
	})
	if !((codes[0] == 200 && codes[1] == 409) || (codes[0] == 409 && codes[1] == 200)) {
		t.Fatalf("codes = %v, want one 200 and one 409", codes)
	}
	if k := count(t, pool, `select count(*) from payments`); k != 1 {
		t.Fatalf("payments = %d", k)
	}
	if k := count(t, pool, `select count(*) from orders where order_status='awaiting_payment'`); k != 1 {
		t.Fatalf("loser must stay awaiting_payment, got %d", k)
	}
}

func TestWaveSyncPushHundredActionsIdempotent(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	const total = 100
	batch := func(from, to int, dupInside bool) []map[string]any {
		var out []map[string]any
		for i := from; i < to; i++ {
			a := map[string]any{"action_id": fmt.Sprintf("bulk-%d", i), "type": "order.record_cash_sale", "device_sequence": i + 1,
				"occurred_at": time.Now().UTC().Format(time.RFC3339), "payload": map[string]any{"order_id": fmt.Sprintf("cs%d", i), "service_type": "dine_in",
					"items": []map[string]any{{"item_id": fmt.Sprintf("it%d", i), "menu_id": "M1", "quantity": 1}}, "accepted_total_rp": 22000, "cash_tendered_rp": 50000}}
			out = append(out, a)
			if dupInside {
				out = append(out, a)
			}
		}
		return out
	}
	push := func(actions []map[string]any) map[string]int {
		t.Helper()
		body, _ := jsonMarshal(map[string]any{"actions": actions})
		rec := doRequest(t, h, "POST", "/api/v1/sync/push", cashier, body)
		if rec.Code != 200 {
			t.Fatalf("push = %d %s", rec.Code, rec.Body.String())
		}
		got := map[string]int{}
		for _, r := range p6Results(t, rec.Body.String()) {
			got[r["outcome"].(string)]++
			if r["outcome"] == "rejected" {
				t.Logf("rejected: %v", r)
			}
		}
		return got
	}
	accepted := 0
	for from := 0; from < total; from += 10 {
		got := push(batch(from, from+10, true)) // every action sent twice in the same batch
		if got["accepted"] != 10 || got["duplicate"] != 10 {
			t.Fatalf("batch %d = %v", from, got)
		}
		accepted += got["accepted"]
	}
	// replay everything: all duplicates, no new money
	for from := 0; from < total; from += 25 {
		if got := push(batch(from, from+25, false)); got["duplicate"] != 25 {
			t.Fatalf("replay %d = %v", from, got)
		}
	}
	if accepted != total {
		t.Fatal(accepted)
	}
	if k := count(t, pool, `select count(*) from orders where source='counter' and payment_status='verified'`); k != total {
		t.Fatalf("orders = %d", k)
	}
	if k := count(t, pool, `select count(distinct queue_number) from orders where queue_number is not null`); k != total {
		t.Fatalf("queue numbers = %d", k)
	}
	if k := count(t, pool, `select count(*) from cash_ledger_entries where payment_id is not null`); k != total {
		t.Fatalf("ledger = %d", k)
	}
}

func TestWaveTwoCashiersSameVersionConflict(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("v1", qrisSaleTotal))
	if rec := qrisVerify(t, h, cashier, "v1", "VER-1", qrisSaleTotal); rec.Code != 200 {
		t.Fatalf("verify %d", rec.Code)
	}
	outcomes := make([]string, 2)
	gate(2, func(i int) {
		a := map[string]any{"action_id": fmt.Sprintf("race-%d", i), "type": "work.record_production", "device_sequence": 1, "occurred_at": time.Now().UTC().Format(time.RFC3339),
			"payload": map[string]any{"order_id": "v1", "group_id": "WG1", "quantity_delta": 1, "expected_version": 1}}
		body, _ := jsonMarshal(map[string]any{"actions": []any{a}})
		rec := doRequest(t, h, "POST", "/api/v1/sync/push", []string{admin, cashier}[i], body)
		outcomes[i] = p6Results(t, rec.Body.String())[0]["outcome"].(string)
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
	if k := count(t, pool, `select completed_quantity from work_requirements where order_id='v1'`); k != 1 {
		t.Fatalf("produced = %d, lost update", k)
	}
}

func TestWavePagingStableWhileRowsAreInserted(t *testing.T) {
	h, _, _, cashier := qrisFixture(t)
	addMove := func(id string) {
		body := fmt.Sprintf(`{"movement_id":%q,"account_id":"drawer","direction":"in","amount_rp":1000,"reason":"tambah"}`, id)
		if rec := doRequest(t, h, "POST", "/api/v1/staff/cash-movements", cashier, body); rec.Code != 201 {
			t.Fatalf("move %s = %d %s", id, rec.Code, rec.Body.String())
		}
	}
	for i := 0; i < 7; i++ {
		addMove(fmt.Sprintf("pre-%d", i))
	}
	seen, path, page := map[string]bool{}, "/api/v1/staff/cash-movements?account_id=drawer&limit=3", 0
	for path != "" {
		rec := doRequest(t, h, "GET", path, cashier, "")
		d := parityJSON(t, rec.Body.String())
		for _, e := range d["items"].([]any) {
			id := e.(map[string]any)["movement_id"].(string)
			if seen[id] {
				t.Fatalf("duplicate %s", id)
			}
			seen[id] = true
		}
		path = ""
		if next, ok := d["next_cursor"].(string); ok {
			path = "/api/v1/staff/cash-movements?account_id=drawer&limit=3&cursor=" + url.QueryEscape(next)
		}
		if page++; page == 1 {
			addMove("during-1") // newer than everything seen: must not shift later pages
			addMove("during-2")
		}
	}
	for i := 0; i < 7; i++ {
		if !seen[fmt.Sprintf("pre-%d", i)] {
			t.Fatalf("pre-%d lost by paging", i)
		}
	}
	// transactions: cash sales added between pages
	push := func(i int) {
		body := fmt.Sprintf(`{"actions":[{"action_id":"tp%d","type":"order.record_cash_sale","device_sequence":%d,"occurred_at":%q,"payload":{"order_id":"tp%d","service_type":"dine_in","items":[{"item_id":"i%d","menu_id":"M1","quantity":1}],"accepted_total_rp":22000,"cash_tendered_rp":50000}}]}`, i, i+1, time.Now().UTC().Format(time.RFC3339), i, i)
		if rec := doRequest(t, h, "POST", "/api/v1/sync/push", cashier, body); rec.Code != 200 {
			t.Fatalf("push %d", rec.Code)
		}
	}
	for i := 0; i < 5; i++ {
		push(i)
	}
	seen, path, page = map[string]bool{}, "/api/v1/staff/transactions?limit=2", 0
	for path != "" {
		rec := doRequest(t, h, "GET", path, cashier, "")
		d := parityJSON(t, rec.Body.String())
		for _, e := range d["items"].([]any) {
			id := fmt.Sprint(e.(map[string]any)["order_id"])
			if seen[id] {
				t.Fatalf("duplicate tx %s", id)
			}
			seen[id] = true
		}
		path = ""
		if next, ok := d["next_cursor"].(string); ok {
			path = "/api/v1/staff/transactions?limit=2&cursor=" + url.QueryEscape(next)
		}
		if page++; page == 1 {
			push(10)
			push(11)
		}
	}
	for i := 0; i < 5; i++ {
		if !seen[fmt.Sprintf("tp%d", i)] {
			t.Fatalf("tp%d lost by paging: %v", i, seen)
		}
	}
}

func TestWaveClosingWithQueuedOrderLeftAndBlockers(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("cq1", qrisSaleTotal))
	if rec := qrisVerify(t, h, cashier, "cq1", "CQ-1", qrisSaleTotal); rec.Code != 200 {
		t.Fatalf("verify %d", rec.Code)
	}
	// an unpaid sale blocks closing; a verified queued one does not
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("cq2", qrisSaleTotal))
	check := func() bool {
		rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions/qa-gate/closing-check", cashier, "")
		return rec.Code == 200 && strings.Contains(rec.Body.String(), `"can_close":true`)
	}
	if check() {
		t.Fatal("awaiting_payment order must block closing")
	}
	if _, err := pool.Exec(context.Background(), `update orders set checkout_deadline_at=now()-interval '1 minute' where id='cq2'`); err != nil {
		t.Fatal(err)
	}
	if !check() {
		t.Fatal("expired unpaid order must not block closing")
	}
	if code, _ := qaAction(t, h, admin, "session.stop_orders", map[string]any{"session_id": "qa-gate", "expected_version": 1}); code != 200 {
		t.Fatal("stop")
	}
	rec := doRequest(t, h, "POST", "/api/v1/staff/cash-counts", cashier, `{"account_id":"drawer","physical_amount_rp":146000,"difference_reason":"x"}`)
	if rec.Code != 201 {
		t.Fatalf("count %d %s", rec.Code, rec.Body.String())
	}
	countID := jsonOf(t, rec.Body.String())["data"].(map[string]any)["count_id"].(string)
	close := func() int {
		return doRequest(t, h, "POST", "/api/v1/staff/operational-sessions/qa-gate/close", cashier, `{"final_count_id":"`+countID+`","declared_paper_entries_complete":true}`).Code
	}
	if code := close(); code != 200 {
		t.Fatalf("close with queued order left = %d", code)
	}
	// the shift is no longer current, so a resend is a clean 404, never a second close
	if code := close(); code != 404 {
		t.Fatalf("repeat close = %d", code)
	}
	if status, _, _, queue, _, _ := orderRow(t, pool, "cq1"); status != "queued" || queue == nil {
		t.Fatalf("queued order disturbed by close: %s %v", status, queue)
	}
}

func jsonMarshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}

func p6Results(t *testing.T, body string) []map[string]any {
	t.Helper()
	var out struct {
		Data struct {
			Results []map[string]any `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || len(out.Data.Results) == 0 {
		t.Fatalf("results: %v %s", err, body)
	}
	return out.Data.Results
}
