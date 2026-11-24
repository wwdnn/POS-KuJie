package test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
)

// orderApp: open shift, table T1, menu m1 (25000, option group "size" optional max 1 with "large" +3000).
func orderApp(t *testing.T) *fiber.App {
	t.Helper()
	app := customerApp(t)
	seedCatalog(t)
	exec(t, `insert into operational_sessions(id,status,cash_account_id,opened_at,opened_by,version) values ('s1','active_accepting','drawer',now(),'cashier',1)`)
	exec(t, `insert into option_groups(id,name,min_select,max_select,version) values ('size','Ukuran',0,1,1)`)
	exec(t, `insert into menu_options(id,group_id,name,price_delta_rp) values ('large','size','Large',3000)`)
	exec(t, `insert into menu_option_group_links(menu_id,group_id) values ('m1','size')`)
	return app
}

const menuPrice = 25000

func basket(id string, total int64, qty int, extra string) string {
	return fmt.Sprintf(`{"order_id":%q,"service_type":"dine_in","accepted_total_rp":%d,"items":[{"item_id":"x-%s","menu_id":"m1","quantity":%d%s}]}`, id, total, id, qty, extra)
}

// guest sends one request with cookie, CSRF token and optional Idempotency-Key.
func guest(t *testing.T, app *fiber.App, s custSession, method, path, key, body string) (int, string) {
	t.Helper()
	res := request(t, app, method, path, "", body, withCookie(s, func(r *http.Request) {
		r.Header.Set("X-CSRF-Token", s.csrf)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
	})...)
	defer res.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := res.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return res.StatusCode, sb.String()
}

func dataOf(t *testing.T, body string) map[string]any {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &env); err != nil || env.Data == nil {
		t.Fatalf("bad body %v: %s", err, body)
	}
	return env.Data
}

// lama: TestCustomerIdempotencyKey
func TestCustomerIdempotencyKey(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	body := basket("k1", menuPrice, 1, "")
	if code, _ := guest(t, app, s, "POST", "/api/v1/customer/orders", "", body); code != 400 {
		t.Fatalf("no header: %d, want 400", code)
	}
	if code, _ := guest(t, app, s, "POST", "/api/v1/customer/orders", "other", body); code != 400 {
		t.Fatalf("key differs from order_id: %d, want 400", code)
	}
}

// lama: TestCustomerRetryAndSubmissionLookup
func TestCustomerRetryAndSubmissionLookup(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	if code, b := guest(t, app, s, "GET", "/api/v1/customer/submissions/s1", "", ""); code != 404 || !strings.Contains(b, "not_found") {
		t.Fatalf("before send: %d %s", code, b)
	}
	body := basket("s1", menuPrice, 1, "")
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "s1", body); code != 201 {
		t.Fatalf("first: %d %s", code, b)
	}
	if code, b := guest(t, app, s, "GET", "/api/v1/customer/submissions/s1", "", ""); code != 200 || !strings.Contains(b, `"state":"created"`) {
		t.Fatalf("after send: %d %s", code, b)
	}
	again := strings.ReplaceAll(body, "x-s1", "other-line-id")
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "s1", again); code != 200 {
		t.Fatalf("retry: %d %s", code, b)
	}
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "s1", basket("s1", menuPrice*2, 2, "")); code != 409 || !strings.Contains(b, "IDEMPOTENCY_CONFLICT") {
		t.Fatalf("different basket: %d %s", code, b)
	}
	other := openT1(t, app)
	if code, b := guest(t, app, other, "GET", "/api/v1/customer/submissions/s1", "", ""); code != 404 || !strings.Contains(b, "not_found") {
		t.Fatalf("foreign guest: %d %s", code, b)
	}
}

// lama: TestCustomerConcurrentSameKeyMakesOneOrder + TestOrderRepositorySerializesUnpaidOrderPerCustomerSession
func TestCustomerConcurrentSameKeyMakesOneOrder(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	body := basket("c1", menuPrice, 1, "")
	codes := make(chan int, 6)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := guest(t, app, s, "POST", "/api/v1/customer/orders", "c1", body)
			codes <- code
		}()
	}
	wg.Wait()
	close(codes)
	created := 0
	for c := range codes {
		switch c {
		case 201:
			created++
		case 200:
		default:
			t.Fatalf("code %d", c)
		}
	}
	if created != 1 || count(t, `select count(*) from orders where id='c1'`) != 1 {
		t.Fatalf("created=%d, want exactly one", created)
	}
}

// lama: TestOrderRepositorySerializesUnpaidOrderPerCustomerSession: two different keys, one guest, one winner.
func TestConcurrentDifferentKeysOneUnpaidOrderWins(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	codes := make(chan int, 2)
	var wg sync.WaitGroup
	for _, id := range []string{"order-1", "order-2"} {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			code, _ := guest(t, app, s, "POST", "/api/v1/customer/orders", id, basket(id, menuPrice, 1, ""))
			codes <- code
		}(id)
	}
	wg.Wait()
	close(codes)
	ok, blocked := 0, 0
	for c := range codes {
		switch c {
		case 201:
			ok++
		case 409:
			blocked++
		default:
			t.Fatalf("code %d", c)
		}
	}
	if ok != 1 || blocked != 1 || count(t, `select count(*) from orders`) != 1 {
		t.Fatalf("success=%d blocked=%d", ok, blocked)
	}
}

// lama: TestOrderRepositoryCreatesPricedSnapshot + TestCreateOrderPricesAndSnapshotsCatalog
func TestOrderPricesAndSnapshotsCatalog(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	total := int64(2 * (menuPrice + 3000))
	code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "p1", basket("p1", total, 2, `,"option_ids":["large"]`))
	if code != 201 {
		t.Fatalf("create: %d %s", code, b)
	}
	d := dataOf(t, b)
	if !strings.HasPrefix(fmt.Sprint(d["order_code"]), "P-") || d["total_due_rp"].(float64) != float64(total) {
		t.Fatalf("order = %v", d)
	}
	var name, opt string
	var unit, line int64
	if err := db.Raw(`select i.menu_name_snapshot,i.unit_price_rp,i.total_rp,o.option_name_snapshot from order_items i join order_item_options o on o.order_item_id=i.id where i.order_id='p1'`).
		Row().Scan(&name, &unit, &line, &opt); err != nil {
		t.Fatal(err)
	}
	if name != "Latte" || opt != "Large" || unit != menuPrice+3000 || line != total {
		t.Fatalf("snapshot %s %s %d %d", name, opt, unit, line)
	}
	if count(t, `select count(*) from change_log where entity_id='p1' and operation='order.upsert'`) != 1 {
		t.Fatal("order not published")
	}
}

// lama: TestCreateOrderRequiresAcceptedServerTotal / TestRepriceAndClosed (kait reprice + tutup)
func TestRepriceAndOrderingClosed(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "r1", basket("r1", 1, 1, "")); code != 409 || !strings.Contains(b, "REPRICE_REQUIRED") {
		t.Fatalf("reprice: %d %s", code, b)
	}
	if count(t, `select count(*) from orders`) != 0 {
		t.Fatal("repriced order must not be saved")
	}
	exec(t, `update operational_sessions set status='stopped_accepting'`)
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "r2", basket("r2", menuPrice, 1, "")); code != 409 || !strings.Contains(b, "ORDERING_CLOSED") {
		t.Fatalf("closed: %d %s", code, b)
	}
	exec(t, `delete from operational_sessions`)
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "r3", basket("r3", menuPrice, 1, "")); code != 409 || !strings.Contains(b, "ORDERING_CLOSED") {
		t.Fatalf("no session: %d %s", code, b)
	}
}

// lama: TestOrderUsesLiveTakeawayFee
func TestOrderUsesLiveTakeawayFee(t *testing.T) {
	app := orderApp(t)
	exec(t, `update cash_settings set takeaway_fee_rp=3500 where id=true`)
	s := openT1(t, app)
	body := fmt.Sprintf(`{"service_type":"takeaway","accepted_total_rp":%d,"items":[{"menu_id":"m1","quantity":2}]}`, 2*menuPrice+3500)
	code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "fee", body)
	d := dataOf(t, b)
	if code != 201 || d["takeaway_fee_rp"].(float64) != 3500 || d["total_due_rp"].(float64) != 2*menuPrice+3500 {
		t.Fatalf("%d %s", code, b)
	}
}

// lama: TestCreateOrderRejectsNonTableServiceType (reserve/kosong/asing ditolak untuk sesi meja)
func TestOrderRejectsServiceTypeMismatch(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	for i, kind := range []string{"reserve", "", "foo"} {
		body := fmt.Sprintf(`{"service_type":%q,"accepted_total_rp":%d,"items":[{"menu_id":"m1","quantity":1}]}`, kind, menuPrice)
		if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", fmt.Sprintf("st%d", i), body); code != 400 {
			t.Fatalf("service_type %q: %d %s", kind, code, b)
		}
	}
}

// lama: TestOrderRejectsQuantityAndNotesOverLimit
func TestOrderRejectsQuantityAndNotesOverLimit(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	if code, _ := guest(t, app, s, "POST", "/api/v1/customer/orders", "q100", basket("q100", menuPrice*100, 100, "")); code != 400 {
		t.Fatalf("quantity 100: %d", code)
	}
	if code, _ := guest(t, app, s, "POST", "/api/v1/customer/orders", "nl", basket("nl", menuPrice, 1, `,"notes":"`+strings.Repeat("é", 201)+`"`)); code != 400 {
		t.Fatalf("notes 201: %d", code)
	}
	ok := basket("ok", menuPrice*99, 99, `,"notes":"`+strings.Repeat("é", 200)+`"`)
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "ok", ok); code != 201 {
		t.Fatalf("at limit: %d %s", code, b)
	}
}

// lama: TestCustomerOrderContractParity
func TestCustomerOrderContractParity(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	body := basket("c1", menuPrice, 1, "")
	cc, cb := guest(t, app, s, "POST", "/api/v1/customer/orders", "c1", body)
	rc, rb := guest(t, app, s, "POST", "/api/v1/customer/orders", "c1", body)
	gc, gb := guest(t, app, s, "GET", "/api/v1/customer/orders/c1", "", "")
	if cc != 201 || rc != 200 || gc != 200 {
		t.Fatalf("codes %d %d %d: %s", cc, rc, gc, rb)
	}
	c, r, g := dataOf(t, cb), dataOf(t, rb), dataOf(t, gb)
	table, _ := c["table"].(map[string]any)
	if table == nil || table["name"] != "T1" || table["table_id"] != "T1" {
		t.Fatalf("201 table incomplete: %v", c["table"])
	}
	items, _ := r["items"].([]any)
	started, _ := r["checkout"].(map[string]any)["started_at"].(string)
	if len(items) != 1 || r["operational_session_id"] == "" || strings.HasPrefix(started, "0001") {
		t.Fatalf("replay thin: %s", rb)
	}
	for _, key := range []string{"table", "items", "operational_session_id", "takeaway_fee_rp", "checkout", "total_due_rp", "order_code", "fulfillment", "refund", "receipt"} {
		for name, m := range map[string]map[string]any{"201": c, "replay": r} {
			if fmt.Sprint(m[key]) != fmt.Sprint(g[key]) {
				t.Errorf("%s %s = %v, GET = %v", name, key, m[key], g[key])
			}
		}
	}
}

// lama: TestCustomerOrderValidationMessages
func TestCustomerOrderValidationMessages(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	line := func(extra string) string {
		return fmt.Sprintf(`{"service_type":"dine_in","accepted_total_rp":%d,"items":[{"menu_id":"m1","quantity":1%s}]}`, menuPrice, extra)
	}
	for i, tc := range []struct {
		name, body string
		code       int
		want       string
		field      string
		errCode    string
	}{
		{"unknown option", line(`,"option_ids":["NOPE"]`), 400, "opsi yang tidak dikenal", "items[0].option_ids", "OPTION_UNKNOWN"},
		{"qty 0", strings.Replace(line(""), `"quantity":1`, `"quantity":0`, 1), 400, "Jumlah per menu", "items[0].quantity", "QUANTITY_INVALID"},
		{"qty 100", strings.Replace(line(""), `"quantity":1`, `"quantity":100`, 1), 400, "Jumlah per menu", "items[0].quantity", "QUANTITY_INVALID"},
		{"notes long", line(`,"notes":"` + strings.Repeat("a", 201) + `"`), 400, "Catatan maksimal 200", "items[0].notes", "NOTES_TOO_LONG"},
		{"service type", strings.Replace(line(""), "dine_in", "reserve", 1), 400, "Jenis layanan", "service_type", "SERVICE_TYPE_MISMATCH"},
		{"empty items", fmt.Sprintf(`{"service_type":"dine_in","accepted_total_rp":%d,"items":[]}`, menuPrice), 400, "minimal satu menu", "items", "ITEMS_EMPTY"},
		{"unavailable menu", strings.Replace(line(""), "m1", "NO-SUCH-MENU", 1), 404, "habis atau tidak aktif", "items[0].menu_id", "ITEM_UNAVAILABLE"},
	} {
		code, out := guest(t, app, s, "POST", "/api/v1/customer/orders", fmt.Sprintf("v%d", i), tc.body)
		if code != tc.code || !strings.Contains(out, tc.want) {
			t.Errorf("%s: %d %s", tc.name, code, out)
		}
		if tc.code == 400 && !strings.Contains(out, `"code":"INVALID_INPUT"`) {
			t.Errorf("%s: code %s", tc.name, out)
		}
		var prob struct {
			Errors []struct{ Field, Code, Message string } `json:"errors"`
		}
		if err := json.Unmarshal([]byte(out), &prob); err != nil || len(prob.Errors) != 1 ||
			prob.Errors[0].Field != tc.field || prob.Errors[0].Code != tc.errCode || prob.Errors[0].Message == "" {
			t.Errorf("%s: errors[] = %+v (%v) want %s/%s", tc.name, prob.Errors, err, tc.field, tc.errCode)
		}
	}
}

// markPaid pays an order through the real path: payment claim, then cashier verify-qris.
func markPaid(t *testing.T, app *fiber.App, s custSession, id string) {
	t.Helper()
	if code, b := claim(t, app, s, id); code != 200 {
		t.Fatalf("claim %s = %d %s", id, code, b)
	}
	verifyQRIS(t, app, login(t, app, "cashier"), id, "ref-"+id, 0, 200)
}

// lama: TestCustomerOrderListKeysetSummaryAndReceipt
func TestCustomerOrderListKeysetSummaryAndReceipt(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("l%d", i)
		if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", id, basket(id, menuPrice, 1, "")); code != 201 {
			t.Fatalf("order %d: %d %s", i, code, b)
		}
		if i == 0 {
			if code, b := guest(t, app, s, "GET", "/api/v1/customer/orders/l0/receipt", "", ""); code != 409 || !strings.Contains(b, "RECEIPT_UNAVAILABLE") {
				t.Fatalf("receipt before payment: %d %s", code, b)
			}
		}
		markPaid(t, app, s, id)
		if i%2 == 1 { // same created_at for two rows: the hard case for a keyset
			exec(t, `update orders set created_at=(select created_at from orders where id=?) where id=?`, fmt.Sprintf("l%d", i-1), id)
		}
	}
	var seen []string
	cursor := ""
	for pages := 0; pages < 10; pages++ {
		path := "/api/v1/customer/orders?limit=2"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		code, b := guest(t, app, s, "GET", path, "", "")
		var out struct {
			Data struct {
				Items []struct {
					OrderID     string `json:"order_id"`
					Refund      struct{ Status string }
					Receipt     struct{ Available bool }
					Fulfillment []struct {
						RequiredQty int64 `json:"required_qty"`
					}
				}
				Next *string `json:"next_cursor"`
			}
		}
		if err := json.Unmarshal([]byte(b), &out); err != nil || code != 200 {
			t.Fatalf("page: %d %s", code, b)
		}
		for _, it := range out.Data.Items {
			seen = append(seen, it.OrderID)
			if it.Refund.Status != "none" || !it.Receipt.Available || len(it.Fulfillment) == 0 || it.Fulfillment[0].RequiredQty != 1 {
				t.Fatalf("summary of %s = %+v", it.OrderID, it)
			}
		}
		if out.Data.Next == nil {
			break
		}
		cursor = *out.Data.Next
	}
	uniq := map[string]bool{}
	for _, id := range seen {
		uniq[id] = true
	}
	if len(seen) != 5 || len(uniq) != 5 {
		t.Fatalf("saw %v, want 5 distinct orders", seen)
	}
	if code, _ := guest(t, app, s, "GET", "/api/v1/customer/orders?cursor=forged", "", ""); code != 400 {
		t.Fatalf("forged cursor: %d", code)
	}
	if code, _ := guest(t, app, s, "GET", "/api/v1/customer/orders?limit=101", "", ""); code != 400 {
		t.Fatalf("limit 101: %d", code)
	}
	if code, b := guest(t, app, s, "GET", "/api/v1/customer/orders/l0/receipt", "", ""); code != 200 || !strings.Contains(b, "ref-l0") {
		t.Fatalf("receipt: %d %s", code, b)
	}
	other := openT1(t, app)
	for _, p := range []string{"/api/v1/customer/orders/l0", "/api/v1/customer/orders/l0/receipt"} {
		if code, _ := guest(t, app, other, "GET", p, "", ""); code != 404 {
			t.Fatalf("%s as other guest: %d", p, code)
		}
	}
}

// lama: TestCustomerRefundSummaryFollowsRefundState (refund dibuat langsung di DB; T105 menulis lewat aksi)
func TestCustomerRefundSummaryFollowsRefundState(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	guest(t, app, s, "POST", "/api/v1/customer/orders", "r1", basket("r1", menuPrice, 1, ""))
	markPaid(t, app, s, "r1")
	exec(t, `insert into refunds(id,order_id,status,reason,amount_rp,created_by,version) values ('rf1','r1','pending_return','dobel',?,'cashier',1)`, menuPrice)
	refund := func() (string, float64, float64) {
		_, b := guest(t, app, s, "GET", "/api/v1/customer/orders/r1", "", "")
		r := dataOf(t, b)["refund"].(map[string]any)
		return r["status"].(string), r["total_rp"].(float64), r["pending_rp"].(float64)
	}
	if st, total, pending := refund(); st != "pending" || total != menuPrice || pending != menuPrice {
		t.Fatalf("before: %s %v %v", st, total, pending)
	}
	exec(t, `update refunds set status='done' where id='rf1'`)
	if st, total, pending := refund(); st != "done" || total != menuPrice || pending != 0 {
		t.Fatalf("after: %s %v %v", st, total, pending)
	}
}

// lama: TestCustomerReadsCarryCheckoutDeadline
func TestCustomerReadsCarryCheckoutDeadline(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "dl-1", basket("dl-1", menuPrice, 1, "")); code != 201 {
		t.Fatalf("create: %d %s", code, b)
	}
	for _, path := range []string{"/api/v1/customer/orders", "/api/v1/customer/orders/dl-1"} {
		_, body := guest(t, app, s, "GET", path, "", "")
		if strings.Contains(body, `"deadline_at":"0001-`) || !strings.Contains(body, `"deadline_at":"20`) {
			t.Fatalf("%s zero deadline: %s", path, body)
		}
	}
}

// lama: TestQueryHidesOrderAfterAccessWindowCloses + TestQueryReportsMissingOrderDistinctly + TestQueryLoadsCancelReason/ItemOptions
func TestCustomerOrderAccessWindowAndReadback(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	guest(t, app, s, "POST", "/api/v1/customer/orders", "w1", basket("w1", menuPrice+3000, 1, `,"option_ids":["large"]`))
	_, b := guest(t, app, s, "GET", "/api/v1/customer/orders/w1", "", "")
	opts := dataOf(t, b)["items"].([]any)[0].(map[string]any)["options"].([]any)
	if len(opts) != 1 || opts[0].(map[string]any)["name"] != "Large" || opts[0].(map[string]any)["group_name"] != "Ukuran" {
		t.Fatalf("options not read: %s", b)
	}
	if code, _ := guest(t, app, s, "GET", "/api/v1/customer/orders/tidak-ada", "", ""); code != 404 {
		t.Fatalf("missing order: %d", code)
	}
	exec(t, `update orders set order_status='cancelled', cancel_reason='Menu habis' where id='w1'`)
	_, b = guest(t, app, s, "GET", "/api/v1/customer/orders/w1", "", "")
	if dataOf(t, b)["cancel_reason"] != "Menu habis" {
		t.Fatalf("cancel_reason: %s", b)
	}
	exec(t, `update orders set access_until=now()-interval '1 minute' where id='w1'`)
	if code, _ := guest(t, app, s, "GET", "/api/v1/customer/orders/w1", "", ""); code != 404 {
		t.Fatalf("expired access: %d", code)
	}
	code, b := do(t, app, "GET", "/api/v1/staff/orders/"+orderCode(t, "w1"), login(t, app, "cashier"), "")
	if code != 200 || !strings.Contains(b, `"removed_items":[]`) {
		t.Fatalf("staff lookup ignores window: %d %s", code, b)
	}
}

func orderCode(t *testing.T, id string) string {
	t.Helper()
	var code string
	if err := db.Raw(`select code from orders where id=?`, id).Row().Scan(&code); err != nil {
		t.Fatal(err)
	}
	return code
}

// lama: TestQuerySeparatesOrdersPerCustomerSession
func TestCustomerOrderListSeparatesSessions(t *testing.T) {
	app := orderApp(t)
	a, b := openT1(t, app), openT1(t, app)
	exec(t, `insert into orders(id,code,operational_session_id,customer_session_id,service_type,order_status,payment_status,subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,version) values
		('o-a','P-10001','s1',?,'dine_in','awaiting_payment','unpaid',18000,0,18000,0,18000,1),
		('o-b','P-10002','s1',?,'dine_in','awaiting_payment','unpaid',18000,0,18000,0,18000,1)`, a.id, b.id)
	_, body := guest(t, app, a, "GET", "/api/v1/customer/orders", "", "")
	items := dataOf(t, body)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["order_id"] != "o-a" {
		t.Fatalf("session list wrong: %s", body)
	}
}

// lama: TestStaffTransactionsListPagesAndFilters (dua penjualan tunai diganti dua order terbayar; kolom method/total tetap diperiksa)
func TestStaffTransactionsListPagesAndFilters(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	admin := login(t, app, "admin")
	exec(t, `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,queue_number,source,version,created_at) values
		('cash-a','P-00001','s1','dine_in','queued','verified',22000,0,22000,22000,0,1,'counter',1,now()-interval '2 minutes'),
		('cash-b','P-00002','s1','dine_in','queued','verified',22000,0,22000,22000,0,2,'counter',1,now()-interval '1 minute')`)
	exec(t, `insert into payments(id,order_id,method,status,amount_rp,cash_tendered_rp,version) values ('p-a','cash-a','cash','verified',22000,50000,1),('p-b','cash-b','cash','verified',22000,50000,1)`)
	for _, token := range []string{cashier, admin} {
		code, b := do(t, app, "GET", "/api/v1/staff/transactions", token, "")
		items := dataOf(t, b)["items"].([]any)
		if code != 200 || len(items) != 2 {
			t.Fatalf("list = %d %s", code, b)
		}
		first := items[0].(map[string]any)
		if first["method"] != "cash" || first["total_rp"].(float64) != 22000 || first["order_id"] != "cash-b" {
			t.Fatalf("row = %v", first)
		}
	}
	_, b := do(t, app, "GET", "/api/v1/staff/transactions?limit=1", cashier, "")
	data := dataOf(t, b)
	cursor, _ := data["next_cursor"].(string)
	if len(data["items"].([]any)) != 1 || cursor == "" {
		t.Fatalf("page 1 = %v", data)
	}
	_, b = do(t, app, "GET", "/api/v1/staff/transactions?limit=1&cursor="+cursor, cashier, "")
	if d := dataOf(t, b); len(d["items"].([]any)) != 1 || d["next_cursor"] != nil {
		t.Fatalf("page 2 = %v", d)
	}
	for q, want := range map[string]int{"%25": 0, "nomatch": 0, "A-02": 1, "a-01": 1, "P-0": 2} {
		_, b := do(t, app, "GET", "/api/v1/staff/transactions?q="+q, cashier, "")
		if n := len(dataOf(t, b)["items"].([]any)); n != want {
			t.Fatalf("q=%s got %d want %d", q, n, want)
		}
	}
	_, b = do(t, app, "GET", "/api/v1/staff/transactions?refund=pending", cashier, "")
	if n := len(dataOf(t, b)["items"].([]any)); n != 0 {
		t.Fatalf("refund filter = %d", n)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/transactions?cursor=bad", cashier, ""); code != 400 {
		t.Fatalf("bad cursor = %d", code)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/transactions", "", ""); code != 401 {
		t.Fatalf("no token = %d", code)
	}
}

// Staff reads: status filter (default awaiting_verification, queue order), by code, paper numbers, progress.
func TestStaffOrderReads(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	s := openT1(t, app)
	guest(t, app, s, "POST", "/api/v1/customer/orders", "q1", basket("q1", menuPrice, 1, ""))
	markPaid(t, app, s, "q1")
	code, b := do(t, app, "GET", "/api/v1/staff/orders?status=queued", cashier, "")
	items := dataOf(t, b)["items"].([]any)
	if code != 200 || len(items) != 1 || items[0].(map[string]any)["order_id"] != "q1" {
		t.Fatalf("queued: %d %s", code, b)
	}
	if _, b = do(t, app, "GET", "/api/v1/staff/orders", cashier, ""); len(dataOf(t, b)["items"].([]any)) != 0 {
		t.Fatalf("default status must be awaiting_verification: %s", b)
	}
	if code, b = do(t, app, "GET", "/api/v1/staff/orders/"+orderCode(t, "q1"), cashier, ""); code != 200 || !strings.Contains(b, `"order_id":"q1"`) {
		t.Fatalf("by code: %d %s", code, b)
	}
	if code, _ = do(t, app, "GET", "/api/v1/staff/orders/P-99999", cashier, ""); code != 404 {
		t.Fatalf("unknown code: %d", code)
	}
	if code, b = do(t, app, "GET", "/api/v1/staff/orders/q1/progress", cashier, ""); code != 200 || !strings.Contains(b, `"required_qty":1`) {
		t.Fatalf("progress: %d %s", code, b)
	}
	exec(t, `insert into emergency_notes(id,operational_session_id,original_order_code,items,created_by,created_at) values ('e1','s1','p-777','[]','cashier',now())`)
	_, b = do(t, app, "GET", "/api/v1/staff/paper-numbers/P-777", cashier, "")
	if d := dataOf(t, b); d["used"] != true || d["code"] != "P-777" {
		t.Fatalf("paper used: %s", b)
	}
	_, b = do(t, app, "GET", "/api/v1/staff/paper-numbers/P-778", cashier, "")
	if dataOf(t, b)["used"] != false {
		t.Fatalf("paper free: %s", b)
	}
	for _, p := range []string{"/api/v1/staff/orders", "/api/v1/staff/orders/q1/progress", "/api/v1/staff/paper-numbers/x"} {
		if code, _ := do(t, app, "GET", p, "", ""); code != 401 {
			t.Fatalf("%s no token = %d", p, code)
		}
	}
}

// Pool penuh: submit dan baca order tidak boleh menahan satu koneksi sambil meminta koneksi kedua.
// Ditemukan lewat uji beban staging (pool 20 habis, semua transaksi saling menunggu).
func TestOrderReadsNeverNeedASecondPoolConnection(t *testing.T) {
	app := orderApp(t)
	s := openT1(t, app)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.SetMaxOpenConns(20) })
	done := make(chan struct{})
	go func() {
		defer close(done)
		if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "p1", basket("p1", menuPrice, 1, "")); code != 201 {
			t.Errorf("submit: %d %s", code, b)
		}
		if code, b := guest(t, app, s, "GET", "/api/v1/customer/orders/p1", "", ""); code != 200 {
			t.Errorf("get: %d %s", code, b)
		}
		if code, b := guest(t, app, s, "GET", "/api/v1/customer/orders", "", ""); code != 200 {
			t.Errorf("list: %d %s", code, b)
		}
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("deadlock: order read holds a pool connection while waiting for another")
	}
}
