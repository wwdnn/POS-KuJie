package test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

// cashApp: orderApp (open shift s1, drawer+cafe) + admin/cashier tokens + a 100.000 opening float in the drawer.
func cashApp(t *testing.T) (app *fiber.App, admin, cashier string) {
	t.Helper()
	app = orderApp(t)
	admin, cashier = login(t, app, "admin"), login(t, app, "cashier")
	exec(t, `insert into cash_ledger_entries(id,cash_account_id,operational_session_id,direction,amount_rp,kind,reason,actor_id,actor_role)
		values('opening','drawer','s1','in',100000,'opening','opening','cashier','cashier')`)
	return
}

func balance(t *testing.T, acct string) int {
	return count(t, `select coalesce(sum(case direction when 'in' then amount_rp else -amount_rp end),0) from cash_ledger_entries where cash_account_id=?`, acct)
}

func apiBalances(t *testing.T, app *fiber.App, token string) map[string]float64 {
	t.Helper()
	code, b := do(t, app, "GET", "/api/v1/staff/cash-accounts", token, "")
	if code != 200 {
		t.Fatalf("accounts = %d %s", code, b)
	}
	out := map[string]float64{}
	for _, a := range jsonData(t, b).([]any) {
		m := a.(map[string]any)
		out[m["cash_account_id"].(string)] = m["balance_rp"].(float64)
	}
	return out
}

// jsonData returns the untyped "data" member of an envelope.
func jsonData(t *testing.T, body string) any {
	t.Helper()
	var out struct {
		Data any `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data
}

// reconcile: the balance the API reports == ledger sum for every account.
func reconcile(t *testing.T, app *fiber.App, token string) {
	t.Helper()
	for id, got := range apiBalances(t, app, token) {
		if want := balance(t, id); float64(want) != got {
			t.Fatalf("%s: api balance %v != ledger %d", id, got, want)
		}
	}
}

// lama: TestTransferTwoSidesAndBalance
func TestTransferTwoSidesAndBalance(t *testing.T) {
	app, _, cashier := cashApp(t)
	body := `{"transfer_id":"tr1","source_account_id":"drawer","destination_account_id":"cafe","amount_rp":30000,"reason":"setoran"}`
	if code, b := do(t, app, "POST", "/api/v1/staff/cash-transfers", cashier, body); code != 201 {
		t.Fatalf("transfer = %d %s", code, b)
	}
	if bal := apiBalances(t, app, cashier); bal["drawer"] != 70000 || bal["cafe"] != 30000 {
		t.Fatalf("balances = %v", bal)
	}
	if code, b := do(t, app, "POST", "/api/v1/staff/cash-transfers", cashier, body); code != 201 { // idempotent retry
		t.Fatalf("retry = %d %s", code, b)
	}
	if n := count(t, `select count(*) from cash_ledger_entries`); n != 3 { // opening + out + in
		t.Fatalf("movements after retry = %d", n)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where transfer_id='tr1'`); n != 2 {
		t.Fatalf("transfer sides = %d", n)
	}
	if bal := apiBalances(t, app, cashier); bal["drawer"] != 70000 || bal["cafe"] != 30000 {
		t.Fatalf("balances after retry = %v", bal)
	}
	reconcile(t, app, cashier)
}

// lama: TestCashRepositoryTransferAndCountCommitAtomically
func TestTransferAndCountCommitTogether(t *testing.T) {
	app, _, cashier := cashApp(t)
	do(t, app, "POST", "/api/v1/staff/cash-transfers", cashier, `{"transfer_id":"transfer-1","source_account_id":"drawer","destination_account_id":"cafe","amount_rp":20000,"reason":"setor kas"}`)
	code, b := do(t, app, "POST", "/api/v1/staff/cash-counts", cashier, `{"count_id":"count-1","account_id":"drawer","physical_amount_rp":79000,"count_type":"closing","difference_reason":"selisih seribu"}`)
	if code != 201 {
		t.Fatalf("count = %d %s", code, b)
	}
	if n := count(t, `select count(*) from cash_transfers`); n != 1 {
		t.Fatalf("transfers = %d", n)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where transfer_id='transfer-1'`); n != 2 {
		t.Fatalf("movements = %d", n)
	}
	if n := count(t, `select count(*) from cash_counts where id='count-1' and expected_amount_rp=80000 and difference_rp=-1000`); n != 1 {
		t.Fatalf("count row wrong: %s", b)
	}
}

// lama: TestRecordManualCashMovementRejectsInsufficientBalance + TestCashRepositoryPreventsConcurrentOverspend
func TestManualMovementOverspendRejectedAndConcurrentOneWinner(t *testing.T) {
	app, _, cashier := cashApp(t)
	if code, _ := do(t, app, "POST", "/api/v1/staff/cash-movements", cashier, `{"movement_id":"big","account_id":"drawer","direction":"out","amount_rp":100001,"reason":"x"}`); code != 409 {
		t.Fatalf("overspend = %d", code)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where id='big'`); n != 0 {
		t.Fatal("rejected movement was written")
	}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = do(t, app, "POST", "/api/v1/staff/cash-movements", cashier, fmt.Sprintf(`{"movement_id":"m-%d","account_id":"drawer","direction":"out","amount_rp":60000,"reason":"race"}`, i))
		}()
	}
	wg.Wait()
	if !(codes[0] == 201 && codes[1] == 409 || codes[0] == 409 && codes[1] == 201) || balance(t, "drawer") != 40000 {
		t.Fatalf("codes %v balance %d", codes, balance(t, "drawer"))
	}
	reconcile(t, app, cashier)
}

// lama: TestRecordCashCountKeepsExpectedAndDifference
func TestCashCountKeepsExpectedAndDifference(t *testing.T) {
	app, admin, cashier := cashApp(t)
	code, b := do(t, app, "POST", "/api/v1/staff/cash-counts", cashier, `{"count_id":"c1","account_id":"drawer","physical_amount_rp":99000,"count_type":"closing","difference_reason":"selisih hitung"}`)
	if code != 201 || !strings.Contains(b, `"expected_amount_rp":100000`) || !strings.Contains(b, `"difference_rp":-1000`) {
		t.Fatalf("count = %d %s", code, b)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/cash-counts", cashier, `{"account_id":"cafe","physical_amount_rp":0}`); code != 403 {
		t.Fatalf("cashier counts cafe = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/cash-counts", admin, `{"account_id":"cafe","physical_amount_rp":0,"count_type":"closing"}`); code != 201 {
		t.Fatalf("admin counts cafe = %d", code)
	}
}

// lama: TestCashMovementsPageNewestFirstWithoutGaps
func TestCashMovementsPageNewestFirstWithoutGaps(t *testing.T) {
	app, _, cashier := cashApp(t)
	for i := 0; i < 5; i++ {
		if code, b := do(t, app, "POST", "/api/v1/staff/cash-movements", cashier, fmt.Sprintf(`{"movement_id":"pg-%d","account_id":"drawer","direction":"in","amount_rp":1000,"reason":"tambah"}`, i)); code != 201 {
			t.Fatalf("seed %d: %d %s", i, code, b)
		}
	}
	seen, pages := map[string]bool{}, 0
	path := "/api/v1/staff/cash-movements?account_id=drawer&limit=2"
	for path != "" {
		code, b := do(t, app, "GET", path, cashier, "")
		if code != 200 {
			t.Fatalf("page: %d %s", code, b)
		}
		data := dataOf(t, b)
		for _, e := range data["items"].([]any) {
			id := e.(map[string]any)["movement_id"].(string)
			if seen[id] {
				t.Fatalf("duplicate %s", id)
			}
			seen[id] = true
		}
		path = ""
		if next, ok := data["next_cursor"].(string); ok {
			path = "/api/v1/staff/cash-movements?account_id=drawer&limit=2&cursor=" + url.QueryEscape(next)
		}
		pages++
	}
	if len(seen) != 6 || pages != 3 { // opening float + 5
		t.Fatalf("seen=%d pages=%d", len(seen), pages)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/cash-movements?cursor=bogus", cashier, ""); code != 400 {
		t.Fatalf("bogus cursor = %d", code)
	}
}

func createAccount(t *testing.T, app *fiber.App, token string, p string) (int, string) {
	return act(t, app, token, fmt.Sprintf("ca-%d", time.Now().UnixNano()), "cash.create_account", p)
}

// lama: TestCashRecapAndCreateAccount + TestWaveCashAccountValidationAndRecapRunningOpening
func TestCashRecapAndCreateAccount(t *testing.T) {
	app, admin, cashier := cashApp(t)
	if code, _ := createAccount(t, app, cashier, `{"cash_account_id":"bca","name":"BCA","kind":"bank"}`); code != 403 {
		t.Fatalf("cashier create = %d", code)
	}
	for name, p := range map[string]string{
		"empty id":    `{"cash_account_id":"","name":"A","kind":"bank"}`,
		"empty name":  `{"cash_account_id":"a","name":"","kind":"bank"}`,
		"long name":   fmt.Sprintf(`{"cash_account_id":"a","name":%q,"kind":"bank"}`, strings.Repeat("n", 101)),
		"negative":    `{"cash_account_id":"a","name":"A","kind":"bank","opening_rp":-1}`,
		"drawer kind": `{"cash_account_id":"a","name":"A","kind":"drawer"}`,
	} {
		if code, _ := createAccount(t, app, admin, p); code != 400 {
			t.Fatalf("%s = %d", name, code)
		}
	}
	if code, _ := createAccount(t, app, admin, `{"cash_account_id":"dana","name":"Dana","kind":"wallet"}`); code != 200 {
		t.Fatal("dana")
	}
	if code, b := createAccount(t, app, admin, `{"cash_account_id":"bca","name":"BCA","kind":"bank","opening_rp":50000}`); code != 200 {
		t.Fatalf("create %d %s", code, b)
	}
	if code, _ := createAccount(t, app, admin, `{"cash_account_id":"bca","name":"BCA","kind":"bank","opening_rp":70000}`); code != 409 {
		t.Fatalf("dup = %d", code)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where cash_account_id='dana'`); n != 0 {
		t.Fatalf("dana ledger = %d", n)
	}
	if n := count(t, `select count(*) from cash_ledger_entries where cash_account_id='bca'`); n != 1 { // failed duplicate adds no opening row
		t.Fatalf("bca ledger = %d", n)
	}
	reconcile(t, app, cashier)

	recap := func(q, token string) (int, map[string]any) {
		code, b := do(t, app, "GET", "/api/v1/staff/cash-recap?"+q, token, "")
		if code != 200 {
			return code, nil
		}
		return 200, dataOf(t, b)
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
	if b := account(d, "bca"); code != 200 || b["opening_rp"].(float64) != 50000 || b["expected_rp"].(float64) != 50000 || b["in_rp"].(float64) != 0 {
		t.Fatalf("opening inside period: %v", d)
	}
	// move the opening 10 days back: it becomes the running balance before From
	exec(t, `update cash_ledger_entries set occurred_at=now()-interval '10 days' where cash_account_id='bca'`)
	code, d = recap(win(now.Add(-time.Hour), now.Add(time.Hour)), admin)
	if b := account(d, "bca"); code != 200 || b["opening_rp"].(float64) != 50000 || b["in_rp"].(float64) != 0 || b["movement_count"].(float64) != 0 {
		t.Fatalf("running opening: %v", b)
	}
	code, d = recap(win(now.AddDate(0, 0, -11), now.Add(time.Hour)), admin)
	if b := account(d, "bca"); code != 200 || b["opening_rp"].(float64) != 50000 || b["expected_rp"].(float64) != 50000 {
		t.Fatalf("opening once: %v", b)
	}
	for q, want := range map[string]int{
		"from=2026-01-01&to=2020-01-01": 400,
		"from=2020-01-01&to=2099-01-01": 400, // span > 366 days
		"from=2026-01-01&to=2027-01-01": 200,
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
	if code, d := recap("", cashier); code != 200 || d["operational_session_id"] != "s1" {
		t.Fatalf("cashier own = %d %v", code, d)
	}
	if code, _ := recap("from=2026-01-01&to=2026-12-31", cashier); code != 403 {
		t.Fatalf("cashier range = %d", code)
	}
	if code, _ := recap("session_id=other", cashier); code != 403 {
		t.Fatalf("cashier other session = %d", code)
	}
	if code, d := recap("session_id=s1", admin); code != 200 || account(d, "drawer")["opening_rp"].(float64) != 100000 {
		t.Fatalf("admin session recap = %d %v", code, d)
	}
	if code, _ := recap("", ""); code != 401 {
		t.Fatalf("anonymous = %d", code)
	}
}

// lama: TestClosingBlockedByActiveOrderThenCloses (check part), TestWaveClosingWithQueuedOrderLeftAndBlockers (check part),
// TestQAClosingBlocksNewButKeepsRunning (closing-check 200). Close/stop actions belong to T106 (session lifecycle).
func TestClosingCheckBarrier(t *testing.T) {
	app, _, cashier := cashApp(t)
	can := func() bool {
		code, b := do(t, app, "GET", "/api/v1/staff/operational-sessions/s1/closing-check", cashier, "")
		if code != 200 {
			t.Fatalf("closing-check = %d %s", code, b)
		}
		return dataOf(t, b)["can_close"] == true
	}
	if !can() {
		t.Fatal("empty shift must be closable")
	}
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("cq1", qrisSaleTotal, "A"))
	if can() {
		t.Fatal("awaiting_payment order must block closing")
	}
	verifyQRIS(t, app, cashier, "cq1", "CQ-1", 0, 200)
	if !can() { // verified and queued does not block
		t.Fatal("queued paid order must not block closing")
	}
	act(t, app, cashier, "a2", "order.create_qris_sale", qrisSale("cq2", qrisSaleTotal, "B"))
	if can() {
		t.Fatal("unpaid sale must block closing")
	}
	exec(t, `update orders set checkout_deadline_at=now()-interval '1 minute' where id='cq2'`)
	if !can() {
		t.Fatal("expired unpaid order must not block closing")
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/operational-sessions/other/closing-check", cashier, ""); code != 404 {
		t.Fatalf("foreign session = %d", code)
	}
	if status, _, _ := orderRow(t, "cq1"); status != "queued" {
		t.Fatalf("queued order disturbed: %s", status)
	}
}

func refundIDOf(t *testing.T, orderID string) (id string) {
	t.Helper()
	if err := db.Raw(`select id from refunds where order_id=? order by created_at limit 1`, orderID).Row().Scan(&id); err != nil {
		t.Fatal(err)
	}
	return
}

// lama: TestQARefundFlowAndComplete + TestDoublePaymentLinkAndRefundComplete
func TestDoublePaymentLinkAndRefundComplete(t *testing.T) {
	app, _, cashier := cashApp(t)
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("d1", qrisSaleTotal, "A"))
	verifyQRIS(t, app, cashier, "d1", "D-1", 0, 200)
	code, b := do(t, app, "POST", "/api/v1/staff/orders/d1/link-double-payment", cashier, fmt.Sprintf(`{"provider_reference":"D-2","amount_rp":%d}`, qrisSaleTotal))
	if code != 200 || !strings.Contains(b, `"refund_id"`) || !strings.Contains(b, "pending_return") {
		t.Fatalf("link double: %d %s", code, b)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/d1/link-double-payment", cashier, fmt.Sprintf(`{"provider_reference":"D-2","amount_rp":%d}`, qrisSaleTotal)); code != 409 {
		t.Fatalf("reused reference = %d", code)
	}
	rid := refundIDOf(t, "d1")
	code, b = do(t, app, "POST", "/api/v1/staff/refunds/"+rid+"/complete", cashier, `{"method":"cash","cash_account_id":"drawer"}`)
	if code != 200 || !strings.Contains(b, `"done"`) {
		t.Fatalf("complete refund: %d %s", code, b)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/refunds/"+rid+"/complete", cashier, `{"method":"cash","cash_account_id":"drawer"}`); code == 200 {
		t.Fatal("refund completed twice")
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/orders/d1/refunds", cashier, ""); code != 200 || !strings.Contains(b, `"done"`) {
		t.Fatalf("refunds of order = %d %s", code, b)
	}
	if n := count(t, `select count(*) from refund_disbursements where refund_id=?`, rid); n != 1 {
		t.Fatalf("disbursements = %d", n)
	}
	if bal := balance(t, "drawer"); bal != 100000-qrisSaleTotal {
		t.Fatalf("drawer = %d", bal)
	}
	reconcile(t, app, cashier)
}

// lama: TestCompleteCashRefundRejectsInsufficientDrawerBalance + TestCompleteQRISRefundRequiresReferenceWithoutCashMovement
// + TestRefundRepositoryOnlyCompletesRefundOnce
func TestRefundCompleteGuardsAndOneWinner(t *testing.T) {
	app, _, cashier := cashApp(t)
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("r1", qrisSaleTotal, "A"))
	verifyQRIS(t, app, cashier, "r1", "R-1", 0, 200)
	do(t, app, "POST", "/api/v1/staff/orders/r1/link-double-payment", cashier, fmt.Sprintf(`{"provider_reference":"R-2","amount_rp":%d}`, qrisSaleTotal))
	rid := refundIDOf(t, "r1")
	exec(t, `update cash_ledger_entries set amount_rp=? where id='opening'`, qrisSaleTotal-1)
	if code, _ := do(t, app, "POST", "/api/v1/staff/refunds/"+rid+"/complete", cashier, `{"method":"cash","cash_account_id":"drawer"}`); code == 200 {
		t.Fatal("insufficient drawer accepted")
	}
	if n := count(t, `select count(*) from refund_disbursements`); n != 0 {
		t.Fatal("disbursement left behind")
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/refunds/"+rid+"/complete", cashier, `{"method":"qris"}`); code == 200 {
		t.Fatal("qris refund without reference accepted")
	}
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = do(t, app, "POST", "/api/v1/staff/refunds/"+rid+"/complete", cashier, fmt.Sprintf(`{"method":"qris","ref":"return-%d"}`, i))
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 200 {
			ok++
		}
	}
	if ok != 1 || count(t, `select count(*) from refund_disbursements where refund_id=?`, rid) != 1 || count(t, `select count(*) from cash_ledger_entries where kind='refund_cash'`) != 0 {
		t.Fatalf("codes %v", codes)
	}
}

func lateOrder(t *testing.T, app *fiber.App, cashier, id string) {
	act(t, app, cashier, "a-"+id, "order.create_qris_sale", qrisSale(id, qrisSaleTotal, "A"))
	exec(t, `update orders set checkout_deadline_at=now()-interval '1 minute' where id=?`, id)
}

// expire: a verify after the deadline commits the expiry and answers 409.
func expire(t *testing.T, app *fiber.App, cashier, id string) {
	verifyQRIS(t, app, cashier, id, "EXP-"+id, 0, 409)
}

// lama: TestQRISSaleVerifiedAfterDeadlineExpiresAndLateMoneyIsRefundable
func TestLatePaymentAfterExpiryBecomesRefund(t *testing.T) {
	app, _, cashier := cashApp(t)
	lateOrder(t, app, cashier, "q1")
	if code, b := do(t, app, "POST", "/api/v1/staff/orders/q1/verify-qris", cashier, fmt.Sprintf(`{"provider_reference":"BANK-LATE","amount_rp":%d}`, qrisSaleTotal)); code != 409 || !strings.Contains(b, "CHECKOUT_EXPIRED") {
		t.Fatalf("verify after deadline = %d %s", code, b)
	}
	if status, _, q := orderRow(t, "q1"); status != "expired" || q != nil {
		t.Fatalf("expiry rolled back or order queued: %s %v", status, q)
	}
	if n := count(t, `select count(*) from work_requirements where order_id='q1'`); n != 0 {
		t.Fatal("expired order reached the kitchen")
	}
	if code, b := do(t, app, "POST", "/api/v1/staff/orders/q1/late-payment", cashier, fmt.Sprintf(`{"provider_reference":"BANK-LATE","amount_rp":%d}`, qrisSaleTotal)); code != 200 {
		t.Fatalf("late payment = %d %s", code, b)
	}
	if n := count(t, `select count(*) from refunds where order_id='q1' and amount_rp=?`, qrisSaleTotal); n != 1 {
		t.Fatalf("late money not queued for refund: %d", n)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/q1/late-payment", cashier, fmt.Sprintf(`{"provider_reference":"BANK-LATE","amount_rp":%d}`, qrisSaleTotal)); code != 409 {
		t.Fatalf("reused late reference = %d", code)
	}
}

// lama: TestLatePaymentSecondRefundCoversNewMoneyOnly
func TestLatePaymentSecondRefundCoversNewMoneyOnly(t *testing.T) {
	app, _, cashier := cashApp(t)
	lateOrder(t, app, cashier, "old")
	expire(t, app, cashier, "old")
	for ref, amount := range map[string]int{"L1": 100000, "L2": 50000} {
		if code, b := do(t, app, "POST", "/api/v1/staff/orders/old/late-payment", cashier, fmt.Sprintf(`{"provider_reference":%q,"amount_rp":%d}`, ref, amount)); code != 200 {
			t.Fatalf("late %s = %d %s", ref, code, b)
		}
	}
	if n := count(t, `select sum(amount_rp) from refunds where order_id='old' and status='pending_return'`); n != 150000 {
		t.Fatalf("refund melebihi uang masuk: %d", n)
	}
	if n := count(t, `select sum(amount_rp) from payments where order_id='old'`); n != 150000 {
		t.Fatalf("payments = %d", n)
	}
}

// lama: TestNotFoundCancelThenLatePayment (claim, mark-not-found, cancel-not-found and late payment, real path)
func TestLatePaymentOnNotFoundOrderKeepsOrderCancelled(t *testing.T) {
	app, _, cashier := cashApp(t)
	s := openT1(t, app)
	submit(t, app, s, "nf")
	if code, _ := claim(t, app, s, "nf"); code != 200 {
		t.Fatalf("claim = %d", code)
	}
	if code, b := do(t, app, "POST", "/api/v1/staff/orders/nf/mark-not-found", cashier, ""); code != 200 {
		t.Fatalf("mark = %d %s", code, b)
	}
	submit(t, app, s, "nf2") // a not-found order does not block a new one
	if code, b := do(t, app, "POST", "/api/v1/staff/orders/nf/cancel-not-found", cashier, `{"reason":"pelanggan tidak bisa tunjukkan bukti"}`); code != 200 {
		t.Fatalf("cancel = %d %s", code, b)
	}
	if code, b := do(t, app, "POST", "/api/v1/staff/orders/nf/late-payment", cashier, fmt.Sprintf(`{"provider_reference":"LATE-1","amount_rp":%d}`, menuPrice)); code != 200 {
		t.Fatalf("late: %d %s", code, b)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/nf/late-payment", cashier, `{"provider_reference":"LATE-2","amount_rp":0}`); code != 400 {
		t.Fatalf("zero amount = %d", code)
	}
	if status, _, q := orderRow(t, "nf"); status != "cancelled" || q != nil {
		t.Fatalf("late payment must not queue order, got %s %v", status, q)
	}
	if n := count(t, `select count(*) from refunds where order_id='nf' and status='pending_return'`); n != 1 {
		t.Fatalf("refund = %d", n)
	}
}

// lama: TestLatePaymentRefundCanBeAllocatedToNewCounterOrder + TestAllocateRefundSpendsLatePaymentOnNewOrder
func TestLatePaymentRefundCanBeAllocatedToNewCounterOrder(t *testing.T) {
	app, _, cashier := cashApp(t)
	lateOrder(t, app, cashier, "q1")
	expire(t, app, cashier, "q1")
	do(t, app, "POST", "/api/v1/staff/orders/q1/late-payment", cashier, fmt.Sprintf(`{"provider_reference":"BANK-LATE","amount_rp":%d}`, qrisSaleTotal+4000))
	rid := refundIDOf(t, "q1")
	act(t, app, cashier, "a2", "order.create_qris_sale", qrisSale("q2", qrisSaleTotal, "B"))
	code, b := do(t, app, "POST", "/api/v1/staff/refunds/"+rid+"/allocate", cashier, `{"order_id":"q2"}`)
	if code != 200 {
		t.Fatalf("allocate = %d %s", code, b)
	}
	if status, payment, q := orderRow(t, "q2"); status != "queued" || payment != "verified" || q == nil {
		t.Fatalf("pesanan baru belum masuk antrean: %s %s %v", status, payment, q)
	}
	if status, _, _ := orderRow(t, "q1"); status != "expired" {
		t.Fatalf("pesanan lama berubah: %s", status)
	}
	if n := count(t, `select count(*) from refunds where id=? and amount_rp=? and status='allocated'`, rid, qrisSaleTotal); n != 1 {
		t.Fatalf("refund terpakai salah")
	}
	if n := count(t, `select count(*) from refunds where order_id='q1' and amount_rp=4000 and status='pending_return'`); n != 1 {
		t.Fatalf("sisa refund salah")
	}
	if n := count(t, `select count(*) from work_requirements where order_id='q2'`); n != 1 {
		t.Fatalf("dapur tidak menerima pesanan baru: %d", n)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/refunds/"+rid+"/allocate", cashier, `{"order_id":"q2"}`); code != 409 {
		t.Fatalf("alokasi ulang = %d", code)
	}
}

// lama: TestPublishOrderCarriesSource (change_log payload keeps order source)
func TestPublishOrderCarriesSource(t *testing.T) {
	app, _, cashier := cashApp(t)
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("o-counter", qrisSaleTotal, "A"))
	submit(t, app, openT1(t, app), "o-table")
	for id, want := range map[string]string{"o-table": "table", "o-counter": "counter"} {
		var got string
		if err := db.Raw(`select payload->>'source' from change_log where entity_id=? order by position desc limit 1`, id).Row().Scan(&got); err != nil || got != want {
			t.Errorf("%s source = %q %v, want %s", id, got, err, want)
		}
	}
}

// Money invariant after sale, transfer and refund: ledger == balance, drawer == opening + cash in - out,
// payments - refunds paid out == money kept.
func TestMoneyReconcilesAfterSaleTransferRefund(t *testing.T) {
	app, _, cashier := cashApp(t)
	cashSale(t, app, cashier, "c1")
	if code, b := do(t, app, "POST", "/api/v1/staff/cash-transfers", cashier, `{"transfer_id":"t1","source_account_id":"drawer","destination_account_id":"cafe","amount_rp":40000,"reason":"setoran"}`); code != 201 {
		t.Fatalf("transfer %d %s", code, b)
	}
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("r1", qrisSaleTotal, "A"))
	verifyQRIS(t, app, cashier, "r1", "R-1", 0, 200)
	do(t, app, "POST", "/api/v1/staff/orders/r1/link-double-payment", cashier, fmt.Sprintf(`{"provider_reference":"R-2","amount_rp":%d}`, qrisSaleTotal))
	if code, b := do(t, app, "POST", "/api/v1/staff/refunds/"+refundIDOf(t, "r1")+"/complete", cashier, `{"method":"cash","cash_account_id":"drawer"}`); code != 200 {
		t.Fatalf("refund %d %s", code, b)
	}
	bal := apiBalances(t, app, cashier)
	if want := 100000 + qrisSaleTotal - 40000 - qrisSaleTotal; bal["drawer"] != float64(want) || bal["cafe"] != 40000 {
		t.Fatalf("balances %v want drawer %d", bal, want)
	}
	reconcile(t, app, cashier)
	for _, a := range []string{"drawer", "cafe"} {
		if b := balance(t, a); float64(b) != bal[a] {
			t.Fatalf("%s ledger %d != api %v", a, b, bal[a])
		}
	}
	// payments (cash sale + two qris) minus refunds owed (one double payment) == revenue kept
	paid := count(t, `select sum(amount_rp) from payments`)
	refunded := count(t, `select coalesce(sum(amount_rp),0) from refunds`)
	if paid != 3*qrisSaleTotal || paid-refunded != 2*qrisSaleTotal {
		t.Fatalf("paid %d refunded %d", paid, refunded)
	}
}

// lama: TestCompleteCashRefundPersistsDisbursementAndDrawerMovement
func TestCashRefundCompletePersistsDisbursementAndDrawerOut(t *testing.T) {
	app, _, cashier := cashApp(t)
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("p1", qrisSaleTotal, "A"))
	verifyQRIS(t, app, cashier, "p1", "P-1", 0, 200)
	do(t, app, "POST", "/api/v1/staff/orders/p1/link-double-payment", cashier, fmt.Sprintf(`{"provider_reference":"P-2","amount_rp":%d}`, qrisSaleTotal))
	rid := refundIDOf(t, "p1")
	amount := count(t, `select amount_rp from refunds where id=?`, rid)

	code, b := do(t, app, "POST", "/api/v1/staff/refunds/"+rid+"/complete", cashier, `{"method":"cash","cash_account_id":"drawer"}`)
	if data := dataOf(t, b); code != 200 || data["status"] != "done" || data["marked_done"] != true {
		t.Fatalf("complete = %d %s", code, b)
	}
	if n := count(t, `select count(*) from refund_disbursements where refund_id=? and amount_rp=?`, rid, amount); n != 1 {
		t.Fatalf("disbursement of %d = %d", amount, n)
	}
	if n := count(t, `select count(*) from cash_ledger_entries e join refund_disbursements d on d.id=e.refund_disbursement_id
		where d.refund_id=? and e.direction='out' and e.kind='refund_cash' and e.cash_account_id='drawer' and e.amount_rp=?`, rid, amount); n != 1 {
		t.Fatalf("drawer out entries = %d", n)
	}
}

// lama: TestRecordCashTransferPersistsBothLedgerSides
func TestCashTransferReturnsIDAndWritesOutAndInSides(t *testing.T) {
	app, _, cashier := cashApp(t)
	code, b := do(t, app, "POST", "/api/v1/staff/cash-transfers", cashier, `{"transfer_id":"transfer-1","source_account_id":"drawer","destination_account_id":"cafe","amount_rp":20000,"reason":"setor kas"}`)
	if code != 201 || dataOf(t, b)["transfer_id"] != "transfer-1" {
		t.Fatalf("transfer = %d %s", code, b)
	}
	for _, side := range []struct{ account, direction string }{{"drawer", "out"}, {"cafe", "in"}} {
		if n := count(t, `select count(*) from cash_ledger_entries where transfer_id='transfer-1' and cash_account_id=? and direction=? and amount_rp=20000`, side.account, side.direction); n != 1 {
			t.Fatalf("%s %s entries = %d", side.account, side.direction, n)
		}
	}
	if n := count(t, `select count(*) from cash_ledger_entries where transfer_id='transfer-1'`); n != 2 {
		t.Fatalf("sides = %d", n)
	}
}
