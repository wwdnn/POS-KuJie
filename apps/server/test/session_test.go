package test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func sessionAct(t *testing.T, app *fiber.App, token, id, typ string, p map[string]any) (int, string) {
	t.Helper()
	return act(t, app, token, id, typ, mustJSON(p))
}

func finalCount(t *testing.T, app *fiber.App, token string, amount int) string {
	t.Helper()
	code, b := do(t, app, "POST", "/api/v1/staff/cash-counts", token, fmt.Sprintf(`{"account_id":"drawer","physical_amount_rp":%d,"difference_reason":"x"}`, amount))
	if code != 201 {
		t.Fatalf("count = %d %s", code, b)
	}
	return dataOf(t, b)["count_id"].(string)
}

func closeBody(t *testing.T, app *fiber.App, token, session, body string) (int, string) {
	t.Helper()
	return do(t, app, "POST", "/api/v1/staff/operational-sessions/"+session+"/close", token, body)
}

// lama: TestOpenSessionBooksOpeningFloatIntoDrawer, ...AllowsOnlyOneConcurrentShift, ...ResendIsIdempotent
func TestSessionOpenBooksFloatOnceAndAllowsOneShift(t *testing.T) {
	app := newApp(t)
	cashier := login(t, app, "cashier")
	open := func(id, sid string) (int, string) {
		return sessionAct(t, app, cashier, id, "session.open", map[string]any{"session_id": sid, "cash_account_id": "drawer", "physical_amount_rp": 200000})
	}
	if code, b := open("o1", "session-1"); code != 200 || !strings.Contains(b, "active_accepting") {
		t.Fatalf("open = %d %s", code, b)
	}
	if n := count(t, `select amount_rp from cash_ledger_entries where operational_session_id='session-1' and kind='opening'`); n != 200000 {
		t.Fatalf("opening float = %d", n)
	}
	if code, _ := open("o1", "session-1"); code != 200 { // resend, same action id
		t.Fatalf("resend = %d", code)
	}
	if code, _ := open("o2", "session-1"); code != 200 { // same session id, new action id: idempotent
		t.Fatalf("same session = %d", code)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where kind='opening'`); n != 1 {
		t.Fatalf("float booked %d times", n)
	}
	if code, _ := open("o3", "session-2"); code != 409 {
		t.Fatalf("second shift = %d, want 409", code)
	}
	if n := count(t, `select count(*) from operational_sessions where status<>'closed'`); n != 1 {
		t.Fatalf("open shifts = %d", n)
	}
}

func TestSessionConcurrentOpenOneWinner(t *testing.T) {
	app := newApp(t)
	cashier := login(t, app, "cashier")
	codes := make([]int, 2)
	done := make(chan int)
	for i := range codes {
		go func(i int) {
			codes[i], _ = sessionAct(t, app, cashier, fmt.Sprint("c", i), "session.open", map[string]any{"session_id": fmt.Sprint("s-", i), "cash_account_id": "drawer", "physical_amount_rp": 1000})
			done <- i
		}(i)
	}
	<-done
	<-done
	if !(codes[0] == 200 && codes[1] == 409 || codes[0] == 409 && codes[1] == 200) {
		t.Fatalf("codes = %v", codes)
	}
	if n := count(t, `select count(*) from operational_sessions where status<>'closed'`); n != 1 {
		t.Fatalf("open shifts = %d", n)
	}
}

// lama: TestSessionGoesFromAcceptingToStoppedToClosed, TestSessionRejectsStaleVersionAndSkippedStep,
// TestResumeOrdersAfterStop, TestWaveResumeOrdersIdempotentAndGuarded
func TestSessionStopResumeGuards(t *testing.T) {
	app, admin, cashier := cashApp(t)
	stop := func(v int) (int, string) {
		return sessionAct(t, app, admin, fmt.Sprint("st", v, t.Name()), "session.stop_orders", map[string]any{"session_id": "s1", "expected_version": v})
	}
	resume := func(tok, id string, v int, sid string) (int, string) {
		return sessionAct(t, app, tok, id, "session.resume_orders", map[string]any{"session_id": sid, "expected_version": v})
	}
	if code, _ := resume(admin, "r0", 1, "s1"); code != 200 { // already accepting: a retry, not a conflict
		t.Fatalf("resume while accepting = %d", code)
	}
	if code, _ := stop(7); code != 409 {
		t.Fatalf("stale stop = %d", code)
	}
	if code, b := stop(1); code != 200 || !strings.Contains(b, "stopped_accepting") {
		t.Fatalf("stop = %d %s", code, b)
	}
	if code, _ := resume(admin, "r1", 1, "s1"); code != 409 {
		t.Fatalf("stale resume = %d", code)
	}
	if code, _ := resume(cashier, "r2", 2, "s1"); code != 200 && code != 403 {
		t.Fatalf("cashier resume = %d", code)
	}
	if code, b := resume(admin, "r3", 2, "s1"); code != 200 || !strings.Contains(b, "active_accepting") {
		t.Fatalf("resume = %d %s", code, b)
	}
	if code, _ := resume(admin, "r4", 2, "s1"); code != 200 { // resend with new id: never an error
		t.Fatalf("resume again = %d", code)
	}
	if code, _ := resume(admin, "r5", 1, "ghost"); code < 400 {
		t.Fatalf("ghost session = %d", code)
	}
}

// lama: TestCloseNeedsOwnFinalCountAndNoUnsettledOrders, TestClosingBlockedByActiveOrderThenCloses,
// TestWaveClosingWithQueuedOrderLeftAndBlockers (close part), TestQAClosingBlocksNewButKeepsRunning
func TestSessionCloseNeedsFinalCountAndBarriers(t *testing.T) {
	app, admin, cashier := cashApp(t)
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("cq1", qrisSaleTotal, "A"))
	verifyQRIS(t, app, cashier, "cq1", "CQ-1", 0, 200)
	act(t, app, cashier, "a2", "order.create_qris_sale", qrisSale("cq2", qrisSaleTotal, "B"))
	if code, _ := sessionAct(t, app, admin, "stop", "session.stop_orders", map[string]any{"session_id": "s1", "expected_version": 1}); code != 200 {
		t.Fatal("stop")
	}
	count1 := finalCount(t, app, cashier, 100000)
	body := `{"final_count_id":"` + count1 + `","declared_paper_entries_complete":true}`
	code, b := closeBody(t, app, cashier, "s1", body)
	if code != 409 || !strings.Contains(b, `"barriers"`) || !strings.Contains(b, `"can_close":false`) || !strings.Contains(b, "cq2") {
		t.Fatalf("blocked close = %d %s", code, b)
	}
	exec(t, `update orders set checkout_deadline_at=now()-interval '1 minute' where id='cq2'`)
	if code, b := closeBody(t, app, cashier, "s1", `{"declared_paper_entries_complete":true}`); code != 400 {
		t.Fatalf("no count = %d %s", code, b)
	}
	if code, _ := closeBody(t, app, cashier, "s1", `{"final_count_id":"nope"}`); code != 400 {
		t.Fatalf("unknown count = %d", code)
	}
	if code, b := closeBody(t, app, cashier, "ghost", body); code != 404 {
		t.Fatalf("foreign session = %d %s", code, b)
	}
	if code, b := closeBody(t, app, cashier, "s1", body); code != 200 || !strings.Contains(b, "closed") {
		t.Fatalf("close = %d %s", code, b)
	}
	if code, _ := closeBody(t, app, cashier, "s1", body); code != 404 { // resend is a clean 404
		t.Fatalf("repeat close = %d", code)
	}
	if status, _, q := orderRow(t, "cq1"); status != "queued" || q == nil {
		t.Fatalf("queued order disturbed: %s %v", status, q)
	}
	// a new shift opens after close
	if code, b := sessionAct(t, app, admin, "re", "session.open", map[string]any{"session_id": "s2", "cash_account_id": "drawer", "physical_amount_rp": 100000}); code != 200 {
		t.Fatalf("reopen = %d %s", code, b)
	}
	// session.close via actions: rejects stale/other count, tested through the action API too
	if code, _ := sessionAct(t, app, admin, "stop2", "session.stop_orders", map[string]any{"session_id": "s2", "expected_version": 1}); code != 200 {
		t.Fatal("stop s2")
	}
	if code, _ := sessionAct(t, app, admin, "cl2", "session.close", map[string]any{"session_id": "s2", "expected_version": 2, "final_count_id": count1}); code < 400 {
		t.Fatalf("close with a count of another session = %d", code)
	}
}

// A queued order with an unpaid difference blocks closing (FR52); an untaken paid reserve needs a decision.
// lama: TestClosingBlocksQueuedOrderWithUnpaidDifference, TestClosingBlocksReserveWithUnpaidDifference, TestClosingSettlesUntakenReserve
func TestSessionClosingQueuedDifferenceAndUntakenReserve(t *testing.T) {
	app, admin, cashier := cashApp(t)
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "A"))
	act(t, app, cashier, "p1", "payment.record_cash", fmt.Sprintf(`{"order_id":"q1","cash_tendered_rp":%d}`, qrisSaleTotal))
	exec(t, `update orders set order_status='queued', payment_status='partial', paid_rp=36000, remaining_due_rp=4000 where id='q1'`)
	check := func() map[string]any {
		_, b := do(t, app, "GET", "/api/v1/staff/operational-sessions/s1/closing-check", cashier, "")
		return dataOf(t, b)
	}
	if check()["can_close"] != false {
		t.Fatal("queued order with unpaid difference must block")
	}
	exec(t, `update orders set payment_status='verified', paid_rp=total_rp, remaining_due_rp=0 where id='q1'`)
	if check()["can_close"] != true {
		t.Fatal("settled order must not block")
	}
	// reserve with a paid difference blocks; fully paid untaken reserve needs a decision
	exec(t, `update orders set service_type='reserve', order_status='reserve_paid', payment_status='partial', paid_rp=36000, remaining_due_rp=4000, queue_number=null where id='q1'`)
	if check()["can_close"] != false {
		t.Fatal("reserve with unpaid difference must block")
	}
	exec(t, `update orders set payment_status='verified', paid_rp=total_rp, remaining_due_rp=0 where id='q1'`)
	sessionAct(t, app, admin, "stop", "session.stop_orders", map[string]any{"session_id": "s1", "expected_version": 1})
	cid := finalCount(t, app, cashier, 100000)
	body := `{"final_count_id":"` + cid + `","declared_paper_entries_complete":true`
	code, b := closeBody(t, app, cashier, "s1", body+`}`)
	if code != 409 || !strings.Contains(b, `"untaken_reserves"`) || !strings.Contains(b, "q1") || strings.Contains(b, `"barriers"`) {
		t.Fatalf("undecided reserve = %d %s", code, b)
	}
	code, b = closeBody(t, app, cashier, "s1", body+`,"reserve_decisions":[{"order_id":"q1","reason":"tidak diambil sampai tutup","refund_id":"refund-q1"}]}`)
	if code != 200 {
		t.Fatalf("decided close = %d %s", code, b)
	}
	if s, _, _ := orderRow(t, "q1"); s != "cancelled" {
		t.Fatalf("reserve status = %s", s)
	}
	if n := count(t, `select amount_rp from refunds where id='refund-q1'`); n != qrisSaleTotal {
		t.Fatalf("refund = %d, want whole paid value", n)
	}
}

// lama: TestReserveFlowKitchenConfirmThenList (confirm half), TestReserveReleaseGivesQueueNumber, TestWaveReserveReleaseRaceAndGuards
func TestReserveConfirmPartialReleaseAndList(t *testing.T) {
	app, admin, cashier := cashApp(t)
	newReserve := func(id string, lines int) custSession {
		s, res := openCustomer(t, app, `{"entry":"reserve"}`)
		if res.StatusCode != 200 {
			t.Fatalf("reserve session = %d", res.StatusCode)
		}
		var items []string
		for i := 0; i < lines; i++ {
			items = append(items, fmt.Sprintf(`{"item_id":"%s-%d","menu_id":"m1","quantity":1}`, id, i))
		}
		body := fmt.Sprintf(`{"order_id":%q,"service_type":"reserve","accepted_total_rp":%d,"items":[%s]}`, id, menuPrice*lines, strings.Join(items, ","))
		if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", id, body); code != 201 {
			t.Fatalf("reserve order = %d %s", code, b)
		}
		return s
	}
	version := func(id string) int { return count(t, `select version from orders where id=?`, id) }
	confirm := func(tok, aid string, p map[string]any) (int, string) {
		return sessionAct(t, app, tok, aid, "reserve.confirm", p)
	}
	s := newReserve("rs1", 2)
	if code, _ := claim(t, app, s, "rs1"); code != 409 {
		t.Fatalf("claim before confirm = %d", code)
	}
	v := version("rs1")
	if code, _ := confirm(cashier, "c0", map[string]any{"order_id": "rs1", "expected_version": v + 3}); code != 409 {
		t.Fatalf("stale confirm = %d", code)
	}
	if code, _ := confirm(cashier, "c1", map[string]any{"order_id": "rs1", "expected_version": v, "unavailable_item_ids": []string{"nope"}}); code != 400 {
		t.Fatalf("unknown line = %d", code)
	}
	var line2 string
	if err := db.Raw(`select max(id) from order_items where order_id='rs1'`).Row().Scan(&line2); err != nil {
		t.Fatal(err)
	}
	if code, b := confirm(cashier, "c2", map[string]any{"order_id": "rs1", "expected_version": v, "unavailable_item_ids": []string{line2}}); code != 200 {
		t.Fatalf("confirm = %d %s", code, b)
	}
	if st, _, _ := orderRow(t, "rs1"); st != "awaiting_payment" || count(t, `select total_rp from orders where id='rs1'`) != menuPrice {
		t.Fatalf("after confirm %s", st)
	}
	if count(t, `select count(*) from reserve_unavailable_items where order_id='rs1'`) != 1 {
		t.Fatal("unavailable line not recorded")
	}
	code, b := guest(t, app, s, "GET", "/api/v1/customer/orders/rs1", "", "")
	removed, _ := dataOf(t, b)["removed_items"].([]any)
	if code != 200 || len(removed) != 1 || removed[0].(map[string]any)["id"] != line2 {
		t.Fatalf("removed_items = %d %s", code, b)
	}
	if code, _ := confirm(cashier, "c3", map[string]any{"order_id": "rs1", "expected_version": v + 1}); code != 409 {
		t.Fatalf("second confirm = %d", code)
	}
	// every line unavailable: cancelled
	newReserve("rs2", 1)
	var only string
	if err := db.Raw(`select id from order_items where order_id='rs2'`).Row().Scan(&only); err != nil {
		t.Fatal(err)
	}
	if code, b := confirm(admin, "c4", map[string]any{"order_id": "rs2", "expected_version": version("rs2"), "unavailable_item_ids": []string{only}}); code != 200 {
		t.Fatalf("cancel confirm = %d %s", code, b)
	}
	if st, _, _ := orderRow(t, "rs2"); st != "cancelled" {
		t.Fatalf("rs2 = %s", st)
	}
	// list: only paid reserves; release gives a queue number once
	exec(t, `update orders set order_status='reserve_paid', payment_status='verified' where id='rs1'`)
	code, b = do(t, app, "GET", "/api/v1/staff/reserves", cashier, "")
	if code != 200 || !strings.Contains(b, `"rs1"`) || strings.Contains(b, `"rs2"`) {
		t.Fatalf("list = %d %s", code, b)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/reserves", "", ""); code != 401 {
		t.Fatalf("anon list = %d", code)
	}
	v = version("rs1")
	if code, _ := sessionAct(t, app, admin, "rl0", "reserve.release", map[string]any{"order_id": "rs1", "expected_version": v + 5}); code != 409 {
		t.Fatalf("stale release = %d", code)
	}
	codes := make([]int, 2)
	done := make(chan int)
	for i, tok := range []string{admin, cashier} {
		go func(i int, tok string) {
			codes[i], _ = sessionAct(t, app, tok, fmt.Sprint("rl", i+1), "reserve.release", map[string]any{"order_id": "rs1", "expected_version": v})
			done <- i
		}(i, tok)
	}
	<-done
	<-done
	if codes[0] != 200 || codes[1] != 200 {
		t.Fatalf("simultaneous release = %v", codes)
	}
	if st, _, q := orderRow(t, "rs1"); st != "queued" || q == nil || version("rs1") != v+1 {
		t.Fatalf("after release %s %v v=%d", st, q, version("rs1"))
	}
	if count(t, `select count(*) from work_requirements where order_id='rs1'`) != 1 || count(t, `select count(*) from orders where queue_number is not null`) != 1 {
		t.Fatal("release must create work and one queue number")
	}
	if code, _ := sessionAct(t, app, cashier, "rl9", "reserve.release", map[string]any{"order_id": "rs2", "expected_version": 1}); code < 400 {
		t.Fatalf("release of non-paid-reserve = %d", code)
	}
	if code, _ := sessionAct(t, app, cashier, "rl10", "reserve.release", map[string]any{"order_id": "ghost", "expected_version": 1}); code < 400 {
		t.Fatalf("release of unknown = %d", code)
	}
}
