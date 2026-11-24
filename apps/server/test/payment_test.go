package test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

// verifyQRIS calls POST /staff/orders/{id}/verify-qris. amount 0 = the order total.
func verifyQRIS(t *testing.T, app *fiber.App, cashier, id, ref string, amount int64, want int) string {
	t.Helper()
	if amount == 0 {
		amount = int64(count(t, "select total_rp from orders where id=?", id))
	}
	code, b := do(t, app, "POST", "/api/v1/staff/orders/"+id+"/verify-qris", cashier,
		fmt.Sprintf(`{"provider_reference":%q,"receiving_account_key":"acct","amount_rp":%d}`, ref, amount))
	if want != 0 && code != want {
		t.Fatalf("verify %s = %d %s, want %d", id, code, b, want)
	}
	return fmt.Sprint(code) + " " + b
}

func claim(t *testing.T, app *fiber.App, s custSession, id string) (int, string) {
	return guest(t, app, s, "POST", "/api/v1/customer/orders/"+id+"/payment-claims", "", "")
}

func orderRow(t *testing.T, id string) (status, payment string, queue *int) {
	t.Helper()
	if err := db.Raw(`select order_status,payment_status,queue_number from orders where id=?`, id).Row().Scan(&status, &payment, &queue); err != nil {
		t.Fatal(err)
	}
	return
}

func submit(t *testing.T, app *fiber.App, s custSession, id string) {
	t.Helper()
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", id, basket(id, menuPrice, 1, "")); code != 201 {
		t.Fatalf("submit %s: %d %s", id, code, b)
	}
}

func qrisSale(id string, total int64, label string) string {
	return fmt.Sprintf(`{"order_id":%q,"service_type":"takeaway","customer_label":%q,"accepted_total_rp":%d,"items":[{"menu_id":"m1","quantity":2}]}`, id, label, total)
}

// 2 x 25000 + 2000 takeaway fee.
const qrisSaleTotal = 52000

// lama: ClaimPaid / handlers_customer (claim) + TestVerifyQRISStoresPaymentAndQueuesOrderAtomically
func TestClaimThenVerifyQueuesOrderWithWork(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	s := openT1(t, app)
	submit(t, app, s, "o1")
	if code, b := claim(t, app, s, "o1"); code != 200 || !strings.Contains(b, "awaiting_verification") {
		t.Fatalf("claim = %d %s", code, b)
	}
	if code, _ := claim(t, app, s, "o1"); code != 200 { // double tap is not an error
		t.Fatalf("second claim = %d", code)
	}
	verifyQRIS(t, app, cashier, "o1", "BANK-1", 0, 200)
	status, payment, queue := orderRow(t, "o1")
	if status != "queued" || payment != "verified" || queue == nil || *queue != 1 {
		t.Fatalf("after verify %s %s %v", status, payment, queue)
	}
	if n := count(t, `select count(*) from work_requirements where order_id='o1'`); n != 1 {
		t.Fatalf("work requirements = %d", n)
	}
	if n := count(t, `select count(*) from payments where order_id='o1' and provider_reference='BANK-1'`); n != 1 {
		t.Fatalf("payments = %d", n)
	}
	if n := count(t, `select count(*) from change_log where entity_id='o1'`); n == 0 {
		t.Fatal("no change feed")
	}
	if code, b := claim(t, app, s, "o1"); code != 409 {
		t.Fatalf("claim on queued order = %d %s", code, b)
	}
	// another guest cannot see the order
	other := openT1(t, app)
	if code, _ := claim(t, app, other, "o1"); code != 404 {
		t.Fatalf("foreign claim = %d", code)
	}
}

// ClaimPaid after the deadline: the expiry is committed, then reported.
func TestClaimAfterDeadlineExpiresAndStaysExpired(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	submit(t, app, s, "o1")
	exec(t, `update orders set checkout_deadline_at=now()-interval '1 minute' where id='o1'`)
	code, b := claim(t, app, s, "o1")
	if code != 409 || !strings.Contains(b, "PAYMENT_WINDOW_EXPIRED") {
		t.Fatalf("claim = %d %s", code, b)
	}
	if status, _, _ := orderRow(t, "o1"); status != "expired" {
		t.Fatalf("expiry rolled back: %s", status)
	}
}

// lama: TestVerifyingQRISSaleQueuesItOnceAndReferenceCannotBeReused
func TestVerifyReferenceCannotBeReusedAndQueuedOrderNotVerifiedAgain(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	s := openT1(t, app)
	submit(t, app, s, "o1")
	claim(t, app, s, "o1")
	verifyQRIS(t, app, cashier, "o1", "BANK-1", 0, 200)
	submit(t, app, s, "o2")
	claim(t, app, s, "o2")
	verifyQRIS(t, app, cashier, "o2", "BANK-1", 0, 409)
	if status, _, q := orderRow(t, "o2"); status != "awaiting_verification" || q != nil {
		t.Fatalf("o2 = %s %v", status, q)
	}
	verifyQRIS(t, app, cashier, "o1", "BANK-2", 0, 409)
	if n := count(t, `select count(*) from payments where order_id='o1'`); n != 1 {
		t.Fatalf("payments = %d", n)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/o1/verify-qris", cashier, `{"provider_reference":"","amount_rp":0}`); code != 400 {
		t.Fatalf("empty body = %d", code)
	}
}

// lama: TestConcurrentVerifyOfOneQRISSaleAppliesOnce
func TestConcurrentVerifyAppliesOnce(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "Budi"))
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := do(t, app, "POST", "/api/v1/staff/orders/q1/verify-qris", cashier,
				fmt.Sprintf(`{"provider_reference":"REF-%d","receiving_account_key":"acct","amount_rp":%d}`, i, qrisSaleTotal))
			codes[i] = code
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 200 {
			ok++
		}
	}
	if ok != 1 || count(t, `select count(*) from payments where order_id='q1'`) != 1 || count(t, `select count(*) from orders where queue_number is not null`) != 1 {
		t.Fatalf("codes %v", codes)
	}
}

// lama: concurrent same bank reference on two orders: one winner.
func TestConcurrentSameReferenceOnTwoOrdersOneWinner(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "A"))
	act(t, app, cashier, "a2", "order.create_qris_sale", qrisSale("q2", qrisSaleTotal, "B"))
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, id := range []string{"q1", "q2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := do(t, app, "POST", "/api/v1/staff/orders/"+id+"/verify-qris", cashier,
				fmt.Sprintf(`{"provider_reference":"SAME","receiving_account_key":"acct","amount_rp":%d}`, qrisSaleTotal))
			codes[i] = code
		}()
	}
	wg.Wait()
	if !(codes[0] == 200 && codes[1] == 409 || codes[0] == 409 && codes[1] == 200) || count(t, `select count(*) from payments where provider_reference='SAME'`) != 1 {
		t.Fatalf("codes %v", codes)
	}
}

// lama: TestQRISSaleVerifiedAfterDeadlineExpires... + AtDeadline + Overpayment
func TestQRISSaleDeadlineAndOverpayment(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "Budi"))
	exec(t, `update orders set checkout_deadline_at=now()-interval '1 minute' where id='q1'`)
	res := verifyQRIS(t, app, cashier, "q1", "BANK-LATE", 0, 409)
	if !strings.Contains(res, "CHECKOUT_EXPIRED") {
		t.Fatal(res)
	}
	if status, _, q := orderRow(t, "q1"); status != "expired" || q != nil || count(t, `select count(*) from work_requirements where order_id='q1'`) != 0 {
		t.Fatalf("expired order %s %v", status, q)
	}
	act(t, app, cashier, "a2", "order.create_qris_sale", qrisSale("q2", qrisSaleTotal, "Budi"))
	exec(t, `update orders set checkout_deadline_at=now()+interval '2 seconds' where id='q2'`)
	verifyQRIS(t, app, cashier, "q2", "BANK-OK", 0, 200)
	act(t, app, cashier, "a3", "order.create_qris_sale", qrisSale("q3", qrisSaleTotal, "Budi"))
	verifyQRIS(t, app, cashier, "q3", "B-1", 30000, 200)
	if _, p, q := orderRow(t, "q3"); p != "partial" || q != nil {
		t.Fatalf("partial %s %v", p, q)
	}
	verifyQRIS(t, app, cashier, "q3", "B-2", 26000, 200)
	if n := count(t, `select count(*) from refunds where order_id='q3' and amount_rp=4000`); n != 1 {
		t.Fatal("overpayment refund missing")
	}
	// conservation: payments - refunds == order total for q3
	if n := count(t, `select (select sum(amount_rp) from payments where order_id='q3')-(select sum(amount_rp) from refunds where order_id='q3')`); n != qrisSaleTotal {
		t.Fatalf("net money %d", n)
	}
	_ = time.Now
}

// lama: TestQRISSaleWaitsForPaymentWithoutTableOrQueue, Idempotent, Rejects*, CapabilityFlag, LabelValidation
func TestQRISSaleCreateAndRejects(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	if code, b := act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "Budi")); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	status, payment, q := orderRow(t, "q1")
	if status != "awaiting_payment" || payment != "unpaid" || q != nil {
		t.Fatalf("%s %s %v", status, payment, q)
	}
	if count(t, `select count(*) from orders where id='q1' and source='counter' and table_id is null and checkout_deadline_at > now()+interval '14 minutes'`) != 1 ||
		count(t, `select count(*) from payments`) != 0 || count(t, `select count(*) from work_requirements`) != 0 {
		t.Fatal("unpaid sale state wrong")
	}
	// retry with another action id returns the stored order
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code, b := act(t, app, cashier, fmt.Sprintf("r%d", i), "order.create_qris_sale", qrisSale("q-retry", qrisSaleTotal, "Budi")); code != 200 {
				t.Errorf("retry %d = %d %s", i, code, b)
			}
		}()
	}
	wg.Wait()
	if count(t, `select count(*) from orders where id='q-retry'`) != 1 || count(t, `select count(*) from order_items where order_id='q-retry'`) != 1 {
		t.Fatal("retry made duplicates")
	}
	for i, tc := range []struct {
		payload string
		want    int
	}{
		{qrisSale("q-a", qrisSaleTotal-1000, "Budi"), 409},
		{`{"order_id":"q-b","customer_label":"M","service_type":"dine_in","accepted_total_rp":0,"items":[]}`, 400},
		{qrisSale("", qrisSaleTotal, "Budi"), 400},
		{`{"order_id":"q-d","customer_label":"M","service_type":"dine_in","accepted_total_rp":1,"items":[{"menu_id":"NOPE","quantity":1}]}`, 409},
		{`{"order_id":"q-c","customer_label":"M","service_type":"dine_in","accepted_total_rp":0,"items":[{"menu_id":"m1","quantity":0}]}`, 400},
		{qrisSale("q-e", qrisSaleTotal, ""), 400},
		{qrisSale("q-f", qrisSaleTotal, strings.Repeat("x", 61)), 400},
		{qrisSale("q-g", qrisSaleTotal, "Bu\ndi"), 400},
		{qrisSale("q-h", qrisSaleTotal, strings.Repeat("x", 60)), 200},
	} {
		if code, b := act(t, app, cashier, fmt.Sprintf("x%d", i), "order.create_qris_sale", tc.payload); code != tc.want {
			t.Errorf("case %d = %d %s want %d", i, code, b, tc.want)
		}
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/actions", "", `{"action_id":"z","type":"order.create_qris_sale","payload":{}}`); code != 401 {
		t.Errorf("anonymous = %d", code)
	}
	exec(t, `update operational_sessions set status='stopped_accepting'`)
	if code, _ := act(t, app, cashier, "closed", "order.create_qris_sale", qrisSale("q-i", qrisSaleTotal, "Budi")); code != 409 {
		t.Errorf("closed shift = %d", code)
	}
}

// lama: TestCashSaleRoundsOnceQueuesAndMovesDrawer, ShortTender, CustomerLabel stored/legacy, replay action_id
func TestCashSaleRoundsQueuesMovesDrawerAndReplays(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	exec(t, `update cash_settings set cash_rounding_mode='up', rounding_multiple_rp=5000`)
	payload := func(id, label string, tender int64) string {
		return fmt.Sprintf(`{"order_id":%q,%s"service_type":"takeaway","items":[{"menu_id":"m1","quantity":2}],"accepted_total_rp":52000,"cash_tendered_rp":%d}`, id, label, tender)
	}
	lbl := `"customer_label":"Budi Santoso",`
	if code, b := act(t, app, cashier, "cs1", "order.record_cash_sale", payload("c1", lbl, 55000)); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	status, pay, q := orderRow(t, "c1")
	if status != "queued" || pay != "verified" || q == nil || *q != 1 {
		t.Fatalf("%s %s %v", status, pay, q)
	}
	if count(t, `select total_rp from orders where id='c1'`) != 55000 || count(t, `select rounding_delta_rp from orders where id='c1'`) != 3000 ||
		count(t, `select amount_rp from cash_ledger_entries where kind='payment_cash'`) != 55000 || count(t, `select count(*) from work_requirements where order_id='c1'`) != 1 {
		t.Fatal("rounding / drawer / work wrong")
	}
	// replay same action id: stored result, no second movement
	if code, _ := act(t, app, cashier, "cs1", "order.record_cash_sale", payload("c1", lbl, 55000)); code != 200 {
		t.Fatalf("replay = %d", code)
	}
	if count(t, `select count(*) from cash_ledger_entries where kind='payment_cash'`) != 1 || count(t, `select count(*) from payments`) != 1 {
		t.Fatal("replay moved money twice")
	}
	// same order id, new action id: duplicate sale refused
	if code, _ := act(t, app, cashier, "cs1b", "order.record_cash_sale", payload("c1", lbl, 55000)); code == 200 {
		t.Fatal("duplicate order id accepted")
	}
	if code, _ := act(t, app, cashier, "cs2", "order.record_cash_sale", payload("c2", lbl, 10000)); code == 200 {
		t.Fatal("short tender accepted")
	}
	if code, _ := act(t, app, cashier, "cs3", "order.record_cash_sale", payload("c3", "", 55000)); code != 200 { // legacy: no label
		t.Fatalf("legacy = %d", code)
	}
	if code, _ := act(t, app, cashier, "cs4", "order.record_cash_sale", payload("c4", `"customer_label":"`+strings.Repeat("x", 61)+`",`, 55000)); code != 400 {
		t.Fatalf("61 chars = %d", code)
	}
	if count(t, `select count(*) from orders where id in ('c2','c4')`) != 0 {
		t.Fatal("rejected sale left rows")
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/transactions?q=santoso", cashier, ""); code != 200 || !strings.Contains(b, "c1") {
		t.Fatalf("search = %d %s", code, b)
	}
}

// lama: TestCashPaymentSettlesExistingCounterOrder, Partial, SecondInstallment, TableOrdersQRISOnly
func TestPaymentRecordCash(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "Budi"))
	cash := func(id, order string, amt int64) int {
		code, _ := act(t, app, cashier, id, "payment.record_cash", fmt.Sprintf(`{"order_id":%q,"cash_tendered_rp":%d}`, order, amt))
		return code
	}
	if cash("p1", "q1", 20000) != 200 {
		t.Fatal("partial")
	}
	if _, p, q := orderRow(t, "q1"); p != "partial" || q != nil {
		t.Fatalf("partial %s %v", p, q)
	}
	if cash("p2", "q1", 40000) != 200 {
		t.Fatal("settle")
	}
	if s, p, q := orderRow(t, "q1"); s != "queued" || p != "verified" || q == nil {
		t.Fatalf("settled %s %s %v", s, p, q)
	}
	if count(t, `select coalesce(sum(amount_rp),0) from cash_ledger_entries where kind='payment_cash'`) != qrisSaleTotal || count(t, `select sum(amount_rp) from payments where order_id='q1'`) != qrisSaleTotal {
		t.Fatal("money not conserved")
	}
	if cash("p2", "q1", 40000) != 200 || count(t, `select count(*) from payments where order_id='q1'`) != 2 {
		t.Fatal("replay")
	}
	// table orders stay QRIS only
	s := openT1(t, app)
	submit(t, app, s, "t1o")
	if cash("p3", "t1o", 30000) == 200 {
		t.Fatal("cash accepted on table order")
	}
}
