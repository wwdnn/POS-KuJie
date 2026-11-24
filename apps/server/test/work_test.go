package test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func cashSale(t *testing.T, app *fiber.App, cashier, id string) {
	t.Helper()
	p := fmt.Sprintf(`{"order_id":%q,"customer_label":"Budi","service_type":"takeaway","items":[{"menu_id":"m1","quantity":2}],"accepted_total_rp":%d,"cash_tendered_rp":%d}`, id, qrisSaleTotal, qrisSaleTotal)
	if code, b := act(t, app, cashier, "sale-"+id, "order.record_cash_sale", p); code != 200 {
		t.Fatalf("cash sale %s = %d %s", id, code, b)
	}
}

func work(t *testing.T, app *fiber.App, cashier, id, typ, payload string) (int, string) {
	t.Helper()
	return act(t, app, cashier, id, typ, payload)
}

func reqVersion(t *testing.T, order, group string) int {
	return count(t, `select version from work_requirements where order_id=? and work_group_id=?`, order, group)
}

// lama: TestRecordProduction*, TestRecordDeliveryCompletesOrderAfterLastGroup,
// TestFulfillmentRepositoryCompletesOrderAfterAllGroupsDelivered, TestFulfillmentWritesArePublishedToChangeFeed,
// TestDispatchRecordsHandoverForQueuedOrder, TestDispatchKeepsEveryReprint
func TestWorkProductionDispatchDeliveryCompletesOrder(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	cashSale(t, app, cashier, "c1")
	exec(t, `delete from change_log`)
	// dispatch: printed twice (reprint is kept), manual once
	for i, m := range []string{"printed", "printed", "manual"} {
		if code, b := work(t, app, cashier, fmt.Sprintf("d%d", i), "work.record_dispatch", fmt.Sprintf(`{"order_id":"c1","group_id":"bar","method":%q}`, m)); code != 200 {
			t.Fatalf("dispatch %d %s", code, b)
		}
	}
	if count(t, `select count(*) from work_dispatches where order_id='c1' and actor_id='cashier'`) != 3 {
		t.Fatal("dispatch trail wrong")
	}
	// overproduction and stale version: rejected, nothing persisted
	for _, p := range []string{`{"order_id":"c1","group_id":"bar","quantity_delta":3,"expected_version":1}`, `{"order_id":"c1","group_id":"bar","quantity_delta":1,"expected_version":9}`, `{"order_id":"c1","group_id":"bar","quantity_delta":0,"expected_version":1}`} {
		if code, _ := work(t, app, cashier, "bad", "work.record_production", p); code != 409 {
			t.Fatalf("bad production %s = %d", p, code)
		}
	}
	if count(t, `select count(*) from fulfillment_records`) != 0 || count(t, `select count(*) from change_log where entity_type='work' and operation='work.progress'`) != 0 {
		t.Fatalf("rejected production left rows: rec=%d log=%d", count(t, `select count(*) from fulfillment_records`), count(t, `select count(*) from change_log where entity_type='work' and operation='work.progress'`))
	}
	if code, b := work(t, app, cashier, "p1", "work.record_production", `{"order_id":"c1","group_id":"bar","quantity_delta":1,"expected_version":1}`); code != 200 {
		t.Fatalf("p1 %d %s", code, b)
	}
	if code, _ := work(t, app, cashier, "p1b", "work.record_production", `{"order_id":"c1","group_id":"bar","quantity_delta":1,"expected_version":1}`); code != 409 {
		t.Fatal("stale version accepted")
	}
	// delivery before completion: conflict
	if code, _ := work(t, app, cashier, "e0", "work.record_delivery", `{"order_id":"c1","group_id":"bar","expected_version":2}`); code != 409 {
		t.Fatal("delivery before production complete accepted")
	}
	if code, b := work(t, app, cashier, "p2", "work.record_production", `{"order_id":"c1","group_id":"bar","quantity_delta":1,"expected_version":2}`); code != 200 || !strings.Contains(b, `"completed"`) {
		t.Fatalf("p2 %d %s", code, b)
	}
	code, b := work(t, app, cashier, "e1", "work.record_delivery", `{"order_id":"c1","group_id":"bar","expected_version":3}`)
	if code != 200 || !strings.Contains(b, `"delivered"`) || !strings.Contains(b, `"completed"`) {
		t.Fatalf("delivery %d %s", code, b)
	}
	if status, pay, _ := orderRow(t, "c1"); status != "completed" || pay != "verified" {
		t.Fatalf("%s %s", status, pay)
	}
	if count(t, `select count(*) from fulfillment_records where work_requirement_id like 'c1/%'`) != 3 {
		t.Fatal("records")
	}
	if count(t, `select count(*) from orders where id='c1' and access_until > now()+interval '4 hours'`) != 1 { // FR100
		t.Fatal("access window not extended on completion")
	}
	// change feed: gapless positions, work.progress per write, order change on completion
	if count(t, `select count(*) from change_log where entity_type='work' and operation='work.progress'`) != 3 || count(t, `select count(*) from change_log where entity_type='order' and entity_id='c1'`) < 1 {
		t.Fatal("change_log missing work/order publish")
	}
	if count(t, `select count(*) from change_log`) != count(t, `select max(position)-min(position)+1 from change_log`) {
		t.Fatal("change_log positions have gaps")
	}
	// replay same action id: stored result, no extra record
	if code, _ := work(t, app, cashier, "e1", "work.record_delivery", `{"order_id":"c1","group_id":"bar","expected_version":3}`); code != 200 {
		t.Fatalf("replay = %d", code)
	}
	if count(t, `select count(*) from fulfillment_records`) != 3 {
		t.Fatal("replay wrote a record")
	}
}

// lama: TestDispatchRejectsUnknownGroupMethodAndOrder, TestDispatchRefusesOrderThatIsNotQueued, auth guard
func TestWorkDispatchRejects(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	cashSale(t, app, cashier, "c1")
	act(t, app, cashier, "q", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "Budi"))
	for name, p := range map[string]string{
		"wrong group":  `{"order_id":"c1","group_id":"dapur","method":"manual"}`,
		"wrong method": `{"order_id":"c1","group_id":"bar","method":"telepati"}`,
		"no order":     `{"order_id":"tidak-ada","group_id":"bar","method":"manual"}`,
		"unpaid order": `{"order_id":"q1","group_id":"bar","method":"manual"}`,
		"empty":        `{}`,
	} {
		if code, b := work(t, app, cashier, "x-"+name, "work.record_dispatch", p); code < 400 || code >= 500 {
			t.Fatalf("%s = %d %s", name, code, b)
		}
	}
	if count(t, `select count(*) from work_dispatches`) != 0 {
		t.Fatal("rejected dispatch persisted")
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/actions", "", `{"action_id":"z","type":"work.record_dispatch","payload":{}}`); code != 401 {
		t.Fatalf("anon = %d", code)
	}
}

// lama: TestFulfillmentRepositorySerializesExpectedVersion
func TestWorkConcurrentProductionOneWinner(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	cashSale(t, app, cashier, "c1")
	codes := make(chan int, 2)
	var wg sync.WaitGroup
	for _, id := range []string{"pa", "pb"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := work(t, app, cashier, id, "work.record_production", `{"order_id":"c1","group_id":"bar","quantity_delta":1,"expected_version":1}`)
			codes <- c
		}()
	}
	wg.Wait()
	close(codes)
	ok, conflict := 0, 0
	for c := range codes {
		switch c {
		case 200:
			ok++
		case 409:
			conflict++
		}
	}
	if ok != 1 || conflict != 1 || count(t, `select completed_quantity from work_requirements where order_id='c1'`) != 1 || count(t, `select count(*) from fulfillment_records`) != 1 {
		t.Fatalf("ok=%d conflict=%d", ok, conflict)
	}
}

// lama: TestFulfillmentRepositoryCompletesOrderWhenFinalGroupsDeliveredConcurrently + one winner per same delivery
func TestWorkConcurrentDeliveries(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	cashSale(t, app, cashier, "c1")
	exec(t, `insert into work_groups(id,name,active,version) values ('kitchen','Dapur',true,1)`)
	exec(t, `insert into work_requirements(id,order_id,work_group_id,status,required_quantity,completed_quantity,version) values ('c1/kitchen','c1','kitchen','completed',1,1,2)`)
	exec(t, `update work_requirements set status='completed',completed_quantity=required_quantity,version=2 where id='c1/bar'`)
	// two groups at once: both succeed, order completes exactly once
	var wg sync.WaitGroup
	codes := make(chan int, 4)
	for _, g := range []string{"bar", "kitchen"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := work(t, app, cashier, "del-"+g, "work.record_delivery", fmt.Sprintf(`{"order_id":"c1","group_id":%q,"expected_version":2}`, g))
			codes <- c
		}()
	}
	wg.Wait()
	for i := 0; i < 2; i++ {
		if c := <-codes; c != 200 {
			t.Fatalf("delivery = %d", c)
		}
	}
	if status, _, _ := orderRow(t, "c1"); status != "completed" || count(t, `select version from orders where id='c1'`) != 2 {
		t.Fatalf("status %s", status)
	}
	// same delivery twice (different action ids) on a second order: one winner
	cashSale(t, app, cashier, "c2")
	exec(t, `update work_requirements set status='completed',completed_quantity=required_quantity,version=2 where order_id='c2'`)
	for _, id := range []string{"w1", "w2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := work(t, app, cashier, id, "work.record_delivery", `{"order_id":"c2","group_id":"bar","expected_version":2}`)
			codes <- c
		}()
	}
	wg.Wait()
	a, b := <-codes, <-codes
	if !(a == 200 && b != 200 || b == 200 && a != 200) || count(t, `select count(*) from fulfillment_records where work_requirement_id='c2/bar' and kind='delivery'`) != 1 {
		t.Fatalf("winners %d %d", a, b)
	}
}

// lama: TestPaperNumberUnique (action half), TestEmergencyNoteIsIdempotentOnResend, TestEmergencyNoteRejectsEmptyContent
func TestEmergencyMatchNote(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	note := func(id, code, items string) (int, string) {
		return act(t, app, cashier, id, "emergency.match_note", fmt.Sprintf(`{"original_order_code":%q,"items":%q}`, code, items))
	}
	if code, b := note("n1", "K-7", "a"); code != 200 {
		t.Fatalf("first %d %s", code, b)
	}
	if code, b := note("n2", " k-7 ", "b"); code != 409 || !strings.Contains(b, "PAPER_NUMBER_USED") {
		t.Fatalf("dup %d %s", code, b)
	}
	if code, _ := note("n1", "K-7", "a"); code != 200 { // resend of the same note
		t.Fatal("resend")
	}
	// same id, different body: refused by the idempotency guard, stored note untouched
	if code, b := act(t, app, cashier, "n1", "emergency.match_note", `{"original_order_code":"K-7","items":"changed"}`); code != 409 || count(t, `select count(*) from emergency_notes where items='a'`) != 1 {
		t.Fatalf("resend overwrote %d %s", code, b)
	}
	if code, _ := note("n3", "K-9", ""); code != 400 {
		t.Fatalf("empty items = %d", code)
	}
	if count(t, `select count(*) from emergency_notes`) != 1 {
		t.Fatal("notes")
	}
	// concurrent same paper number: one winner
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for _, id := range []string{"m1", "m2"} {
		wg.Add(1)
		go func() { defer wg.Done(); c, _ := note(id, "K-50", "x"); codes <- c }()
	}
	wg.Wait()
	a, b := <-codes, <-codes
	if !(a == 200 && b == 409 || a == 409 && b == 200) || count(t, `select count(*) from emergency_notes where original_order_code='K-50'`) != 1 {
		t.Fatalf("paper race %d %d", a, b)
	}
	for path, want := range map[string]bool{"K-7": true, "k-8": false} {
		_, body := do(t, app, "GET", "/api/v1/staff/paper-numbers/"+path, cashier, "")
		var r struct{ Data struct{ Used bool } }
		if json.Unmarshal([]byte(body), &r) != nil || r.Data.Used != want {
			t.Fatalf("%s used: %s", path, body)
		}
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/paper-numbers/K-7", "", ""); code != 401 {
		t.Fatalf("anon = %d", code)
	}
}

// lama verify-qris returned domain.Order raw. Key fields must stay: status/payment, no table for a counter order.
func TestVerifyQRISResponseShape(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "Budi"))
	res := verifyQRIS(t, app, cashier, "q1", "REF-1", 0, 200)
	var r struct {
		Data struct {
			Order   map[string]any `json:"order"`
			Refunds []any          `json:"refunds"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(res, " ", 2)[1]), &r); err != nil {
		t.Fatal(err, res)
	}
	o := r.Data.Order
	if o["order_id"] != "q1" || o["order_status"] != "queued" || o["payment_status"] != "verified" || o["customer_label"] != "Budi" {
		t.Fatalf("order = %v", o)
	}
	if _, has := o["table"]; has {
		t.Fatalf("counter order must not carry table: %v", o["table"])
	}
	if items, _ := o["items"].([]any); len(items) != 1 {
		t.Fatalf("items = %v", o["items"])
	}
	if o["queue_number"] == nil || r.Data.Refunds == nil && !strings.Contains(res, `"refunds"`) {
		t.Fatalf("queue/refunds missing: %s", res)
	}
}

// lama: TestQRISSaleCapabilityFlagStopsNewSalesButKeepsExistingOnes (cash stays open)
func TestQRISFlagOffRejectsNewQRISSaleKeepsCash(t *testing.T) {
	t.Setenv("POS_QRIS_ENABLED", "false")
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	if code, b := act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q2", qrisSaleTotal, "Budi")); code != 503 || !strings.Contains(b, "CAPABILITY_OFF") {
		t.Fatalf("qris with flag off = %d %s", code, b)
	}
	if count(t, `select count(*) from orders`) != 0 {
		t.Fatal("rejected sale left a row")
	}
	cashSale(t, app, cashier, "c1")
	if status, _, _ := orderRow(t, "c1"); status != "queued" {
		t.Fatal(status)
	}
}

// lama: TestCashSaleConcurrentSalesGetDistinctQueueNumbers + same order id twice: one winner, one payment
func TestCashSaleConcurrent(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b"} {
		wg.Add(1)
		go func() { defer wg.Done(); cashSale(t, app, cashier, id) }()
	}
	wg.Wait()
	if count(t, `select count(distinct queue_number) from orders`) != 2 || count(t, `select count(*) from payments`) != 2 {
		t.Fatal("queue numbers not distinct")
	}
	codes := make(chan int, 2)
	for _, id := range []string{"s1", "s2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := act(t, app, cashier, id, "order.record_cash_sale", fmt.Sprintf(`{"order_id":"same","customer_label":"Budi","service_type":"takeaway","items":[{"menu_id":"m1","quantity":2}],"accepted_total_rp":%d,"cash_tendered_rp":%d}`, qrisSaleTotal, qrisSaleTotal))
			codes <- c
		}()
	}
	wg.Wait()
	x, y := <-codes, <-codes
	if !(x == 200 && y != 200 || y == 200 && x != 200) {
		t.Fatalf("winners %d %d", x, y)
	}
	if count(t, `select count(*) from payments where order_id='same'`) != 1 || count(t, `select count(*) from cash_ledger_entries where kind='payment_cash'`) != 3 {
		t.Fatal("double money")
	}
}

// lama: TestRecordProductionUpdatesRequirementAtomically
func TestWorkProductionUpdatesRequirementAndRecordTogether(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	cashSale(t, app, cashier, "c1")

	code, b := work(t, app, cashier, "p1", "work.record_production", `{"order_id":"c1","group_id":"bar","quantity_delta":2,"expected_version":1}`)
	data := dataOf(t, b)
	if code != 200 || data["completed_quantity"] != float64(2) || data["status"] != "completed" || data["version"] != float64(2) {
		t.Fatalf("production = %d %s", code, b)
	}
	if n := count(t, `select count(*) from fulfillment_records where kind='production' and quantity=2 and work_requirement_id='c1/bar'`); n != 1 {
		t.Fatalf("production records = %d", n)
	}
	if n := count(t, `select count(*) from work_requirements where id='c1/bar' and completed_quantity=2 and version=2`); n != 1 {
		t.Fatal("requirement row not updated with the record")
	}
}

// lama: TestRecordProductionRejectsOverproduction
func TestWorkProductionRejectsOverproductionAfterPartial(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	cashSale(t, app, cashier, "c1")
	if code, b := work(t, app, cashier, "p1", "work.record_production", `{"order_id":"c1","group_id":"bar","quantity_delta":1,"expected_version":1}`); code != 200 {
		t.Fatalf("p1 = %d %s", code, b)
	}

	if code, _ := work(t, app, cashier, "p2", "work.record_production", `{"order_id":"c1","group_id":"bar","quantity_delta":2,"expected_version":2}`); code != 409 {
		t.Fatalf("overproduction = %d", code)
	}
	if n := count(t, `select count(*) from fulfillment_records`); n != 1 {
		t.Fatalf("invalid production persisted: %d records", n)
	}
}
