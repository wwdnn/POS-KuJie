package httpapi

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/ops"
	"github.com/thekujie/server/internal/postgres"
)

func qrisSale(orderID string, total int64) map[string]any {
	return map[string]any{"order_id": orderID, "service_type": "takeaway", "customer_label": "Budi", "accepted_total_rp": total,
		"items": []map[string]any{{"menu_id": "M1", "quantity": 2}}}
}

// 2 x 22000 + 2000 takeaway fee from the default settings.
const qrisSaleTotal = 46000

func qrisVerify(t *testing.T, h http.Handler, token, orderID, ref string, amount int64) *httptest.ResponseRecorder {
	t.Helper()
	body := fmt.Sprintf(`{"provider_reference":%q,"receiving_account_key":"acct","amount_rp":%d}`, ref, amount)
	return doRequest(t, h, "POST", "/api/v1/staff/orders/"+orderID+"/verify-qris", token, body)
}

func orderRow(t *testing.T, pool *pgxpool.Pool, id string) (status, payment, source string, queue *int, table *string, deadline *time.Time) {
	t.Helper()
	err := pool.QueryRow(t.Context(), `select order_status,payment_status,source,queue_number,table_id,checkout_deadline_at from orders where id=$1`, id).
		Scan(&status, &payment, &source, &queue, &table, &deadline)
	if err != nil {
		t.Fatalf("order %s: %v", id, err)
	}
	return
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) (n int) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return
}

// rebuild makes a second router on the same database so a test can flip an
// environment flag after the first one was built.
func rebuild(t *testing.T, pool *pgxpool.Pool) http.Handler {
	t.Helper()
	return NewRouterWithServices(slog.New(slog.NewTextHandler(io.Discard, nil)), postgres.NewServices(pool, ops.NewMediaStore(t.TempDir())), pool)
}

func qrisFixture(t *testing.T) (http.Handler, *pgxpool.Pool, string, string) {
	t.Helper()
	h, pool := newTestAPI(t)
	h = NewRouterWithServices(slog.New(slog.NewTextHandler(os.Stderr, nil)), postgres.NewServices(pool, ops.NewMediaStore(t.TempDir())), pool)
	admin, cashier := loginAs(t, h, "admin"), loginAs(t, h, "cashier")
	qaSeed(t, h, admin)
	return h, pool, admin, cashier
}

func TestQRISSaleWaitsForPaymentWithoutTableOrQueue(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	code, body := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	status, payment, source, queue, table, deadline := orderRow(t, pool, "q1")
	if status != "awaiting_payment" || payment != "unpaid" || source != "counter" || queue != nil || table != nil {
		t.Fatalf("order = %s %s %s queue=%v table=%v", status, payment, source, queue, table)
	}
	if deadline == nil || time.Until(*deadline) < 14*time.Minute || time.Until(*deadline) > 15*time.Minute+time.Second {
		t.Fatalf("deadline = %v, want about 15 minutes", deadline)
	}
	if n := count(t, pool, `select count(*) from work_requirements where order_id='q1'`); n != 0 {
		t.Fatalf("unpaid order already has %d work requirements, kitchen would start it", n)
	}
	if n := count(t, pool, `select count(*) from payments where order_id='q1'`) + count(t, pool, `select count(*) from cash_ledger_entries`); n != 1 { // only the opening float
		t.Fatalf("money rows = %d, an unpaid sale must move no money", n)
	}
	if n := count(t, pool, `select count(*) from order_items where order_id='q1'`); n != 1 {
		t.Fatalf("items = %d", n)
	}
	if n := count(t, pool, `select count(*) from change_log where entity_id='q1'`); n == 0 {
		t.Fatal("no change feed entry, tablets would never see the order")
	}
}

func TestQRISSaleIsIdempotentAndConcurrentRetriesCreateOneOrder(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	var wg sync.WaitGroup
	codes := make([]int, 10)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Same order id, different action ids: the tablet resent after a lost reply.
			codes[i], _ = qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q-retry", qrisSaleTotal))
		}()
	}
	wg.Wait()
	for i, c := range codes {
		if c != 200 {
			t.Errorf("retry %d = %d", i, c)
		}
	}
	if n := count(t, pool, `select count(*) from orders where source='counter'`); n != 1 {
		t.Fatalf("orders = %d, want 1", n)
	}
	if n := count(t, pool, `select count(*) from order_items where order_id='q-retry'`); n != 1 {
		t.Fatalf("items = %d, want 1", n)
	}
}

func TestQRISSaleRejectsStalePriceClosedShiftAndBadInput(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	cases := map[string]struct {
		payload map[string]any
		want    int
	}{
		"stale price":    {qrisSale("q-a", qrisSaleTotal-1000), 409},
		"empty cart":     {map[string]any{"order_id": "q-b", "customer_label": "Meja 1", "service_type": "dine_in", "accepted_total_rp": 0, "items": []any{}}, 400},
		"no order id":    {qrisSale("", qrisSaleTotal), 400},
		"zero quantity":  {map[string]any{"order_id": "q-c", "customer_label": "Meja 1", "service_type": "dine_in", "accepted_total_rp": 0, "items": []map[string]any{{"menu_id": "M1", "quantity": 0}}}, 400},
		"unknown menu":   {map[string]any{"order_id": "q-d", "customer_label": "Meja 1", "service_type": "dine_in", "accepted_total_rp": 1, "items": []map[string]any{{"menu_id": "NOPE", "quantity": 1}}}, 409},
		"long notes":     {map[string]any{"order_id": "q-e", "customer_label": "Meja 1", "service_type": "dine_in", "accepted_total_rp": 22000, "items": []map[string]any{{"menu_id": "M1", "quantity": 1, "notes": strings.Repeat("x", 501)}}}, 400},
		"unknown option": {map[string]any{"order_id": "q-f", "customer_label": "Meja 1", "service_type": "dine_in", "accepted_total_rp": 22000, "items": []map[string]any{{"menu_id": "M1", "quantity": 1, "option_ids": []string{"NOPE"}}}}, 409},
	}
	for name, tc := range cases {
		if code, body := qaAction(t, h, cashier, "order.create_qris_sale", tc.payload); code != tc.want {
			t.Errorf("%s = %d %s, want %d", name, code, body, tc.want)
		}
	}
	if n := count(t, pool, `select count(*) from orders`); n != 0 {
		t.Fatalf("%d orders written by rejected requests", n)
	}
	if code, _ := qaAction(t, h, admin, "menu.set_availability", map[string]any{"menu_id": "M1", "available": false, "expected_version": 1}); code != 200 {
		t.Fatal("set availability")
	}
	if code, _ := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q-g", qrisSaleTotal)); code != 409 {
		t.Errorf("sold out menu = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "session.stop_orders", map[string]any{"session_id": "qa-gate", "expected_version": 1}); code != 200 {
		t.Fatal("stop orders")
	}
	if code, _ := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q-h", qrisSaleTotal)); code != 409 {
		t.Errorf("sale after orders stopped = %d", code)
	}
}

func TestQRISSaleRequiresLoginAndIsNotAcceptedOffline(t *testing.T) {
	h, _, _, cashier := qrisFixture(t)
	if code, _ := qaAction(t, h, "", "order.create_qris_sale", qrisSale("q-x", qrisSaleTotal)); code != 401 {
		t.Errorf("anonymous = %d", code)
	}
	res := fmt.Sprint(p6Push(t, h, cashier, `{"actions":[{"action_id":"off1","type":"order.create_qris_sale","device_sequence":1,"occurred_at":"2026-11-05T02:05:00Z","payload":{"order_id":"q-off","service_type":"takeaway","items":[{"menu_id":"M1","quantity":1}],"accepted_total_rp":24000}}]}`))
	if !strings.Contains(res, "ACTION_NOT_OFFLINE") {
		t.Fatalf("offline replay must be refused, price and deadline come from the server: %s", res)
	}
}

func TestVerifyingQRISSaleQueuesItOnceAndReferenceCannotBeReused(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	for _, id := range []string{"q1", "q2"} {
		if code, body := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale(id, qrisSaleTotal)); code != 200 {
			t.Fatalf("%d %s", code, body)
		}
	}
	if rec := qrisVerify(t, h, cashier, "q1", "BANK-1", qrisSaleTotal); rec.Code != 200 {
		t.Fatalf("verify = %d %s", rec.Code, rec.Body.String())
	}
	status, payment, _, queue, table, _ := orderRow(t, pool, "q1")
	if status != "queued" || payment != "verified" || queue == nil || *queue != 1 || table != nil {
		t.Fatalf("after verify: %s %s queue=%v table=%v", status, payment, queue, table)
	}
	if n := count(t, pool, `select count(*) from work_requirements where order_id='q1'`); n != 1 {
		t.Fatalf("work requirements = %d", n)
	}
	if rec := qrisVerify(t, h, cashier, "q2", "BANK-1", qrisSaleTotal); rec.Code != 409 {
		t.Fatalf("reused reference = %d, one transfer must not pay two sales", rec.Code)
	}
	if status, _, _, queue, _, _ := orderRow(t, pool, "q2"); status != "awaiting_payment" || queue != nil {
		t.Fatalf("q2 moved to %s queue=%v after a rejected reference", status, queue)
	}
	if rec := qrisVerify(t, h, cashier, "q1", "BANK-2", qrisSaleTotal); rec.Code != 409 {
		t.Fatalf("verifying a queued order again = %d", rec.Code)
	}
	if n := count(t, pool, `select count(*) from payments where order_id='q1'`); n != 1 {
		t.Fatalf("payments = %d, double verify must not add money", n)
	}
}

func TestConcurrentVerifyOfOneQRISSaleAppliesOnce(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	var wg sync.WaitGroup
	codes := make([]int, 8)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = qrisVerify(t, h, cashier, "q1", fmt.Sprintf("REF-%d", i), qrisSaleTotal).Code
		}()
	}
	wg.Wait()
	ok := 0
	for _, c := range codes {
		if c == 200 {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("%d verifications succeeded: %v", ok, codes)
	}
	if n := count(t, pool, `select count(*) from payments where order_id='q1'`); n != 1 {
		t.Fatalf("payments = %d", n)
	}
	if n := count(t, pool, `select count(*) from orders where queue_number is not null`); n != 1 {
		t.Fatalf("queue numbers = %d", n)
	}
}

func TestQRISSaleVerifiedAfterDeadlineExpiresAndLateMoneyIsRefundable(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	if _, err := pool.Exec(t.Context(), `update orders set checkout_deadline_at=now()-interval '1 minute' where id='q1'`); err != nil {
		t.Fatal(err)
	}
	if rec := qrisVerify(t, h, cashier, "q1", "BANK-LATE", qrisSaleTotal); rec.Code != 409 || !strings.Contains(rec.Body.String(), "CHECKOUT_EXPIRED") {
		t.Fatalf("verify after deadline = %d %s", rec.Code, rec.Body.String())
	}
	status, _, _, queue, _, _ := orderRow(t, pool, "q1")
	if status != "expired" || queue != nil {
		t.Fatalf("expiry was rolled back or order queued: %s queue=%v", status, queue)
	}
	if n := count(t, pool, `select count(*) from work_requirements where order_id='q1'`); n != 0 {
		t.Fatal("expired order reached the kitchen")
	}
	rec := doRequest(t, h, "POST", "/api/v1/staff/orders/q1/late-payment", cashier, fmt.Sprintf(`{"provider_reference":"BANK-LATE","amount_rp":%d}`, qrisSaleTotal))
	if rec.Code != 200 {
		t.Fatalf("late payment = %d %s", rec.Code, rec.Body.String())
	}
	if n := count(t, pool, `select count(*) from refunds where order_id='q1' and amount_rp=$1`, qrisSaleTotal); n != 1 {
		t.Fatalf("late money not queued for refund: %d", n)
	}
}

func TestQRISSaleVerifiedExactlyAtDeadlineIsAccepted(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	if _, err := pool.Exec(t.Context(), `update orders set checkout_deadline_at=now()+interval '2 seconds' where id='q1'`); err != nil {
		t.Fatal(err)
	}
	if rec := qrisVerify(t, h, cashier, "q1", "BANK-OK", qrisSaleTotal); rec.Code != 200 {
		t.Fatalf("verify just inside window = %d %s", rec.Code, rec.Body.String())
	}
}

func TestQRISSaleOverpaymentCreatesRefundAndUnderpaymentKeepsItWaiting(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	if rec := qrisVerify(t, h, cashier, "q1", "B-1", 30000); rec.Code != 200 {
		t.Fatalf("partial = %d %s", rec.Code, rec.Body.String())
	}
	if status, payment, _, queue, _, _ := orderRow(t, pool, "q1"); payment != "partial" || queue != nil || status == "queued" {
		t.Fatalf("partial payment queued the order: %s %s %v", status, payment, queue)
	}
	if rec := qrisVerify(t, h, cashier, "q1", "B-2", 20000); rec.Code != 200 {
		t.Fatalf("top up = %d %s", rec.Code, rec.Body.String())
	}
	if n := count(t, pool, `select count(*) from refunds where order_id='q1' and amount_rp=4000`); n != 1 {
		t.Fatalf("overpayment refund missing")
	}
}

func TestQRISSaleCapabilityFlagStopsNewSalesButKeepsExistingOnes(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	t.Setenv("POS_QRIS_ENABLED", "false")
	off := rebuild(t, pool)
	cashier2 := loginAs(t, off, "cashier")
	if code, body := qaAction(t, off, cashier2, "order.create_qris_sale", qrisSale("q2", qrisSaleTotal)); code != 503 || !strings.Contains(body, "CAPABILITY_OFF") {
		t.Fatalf("new sale with flag off = %d %s", code, body)
	}
	var code string
	if err := pool.QueryRow(t.Context(), `select code from orders where id='q1'`).Scan(&code); err != nil {
		t.Fatal(err)
	}
	if rec := doRequest(t, off, "GET", "/api/v1/staff/orders/"+code, cashier2, ""); rec.Code != 200 {
		t.Fatalf("existing order unreadable with flag off: %d", rec.Code)
	}
	if rec := qrisVerify(t, off, cashier2, "q1", "BANK-1", qrisSaleTotal); rec.Code != 200 {
		t.Fatalf("existing order not verifiable with flag off: %d %s", rec.Code, rec.Body.String())
	}
}

// FR35 + FR69: uang pembayaran terlambat dipakai membeli pesanan konter baru.
func TestLatePaymentRefundCanBeAllocatedToNewCounterOrder(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	if _, err := pool.Exec(t.Context(), `update orders set checkout_deadline_at=now()-interval '1 minute' where id='q1'`); err != nil {
		t.Fatal(err)
	}
	qrisVerify(t, h, cashier, "q1", "BANK-LATE", qrisSaleTotal)
	if rec := doRequest(t, h, "POST", "/api/v1/staff/orders/q1/late-payment", cashier, fmt.Sprintf(`{"provider_reference":"BANK-LATE","amount_rp":%d}`, qrisSaleTotal)); rec.Code != 200 {
		t.Fatalf("late payment = %d %s", rec.Code, rec.Body.String())
	}
	var refundID string
	if err := pool.QueryRow(t.Context(), `select id from refunds where order_id='q1'`).Scan(&refundID); err != nil {
		t.Fatal(err)
	}
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q2", qrisSaleTotal))
	rec := doRequest(t, h, "POST", "/api/v1/staff/refunds/"+refundID+"/allocate", cashier, `{"order_id":"q2"}`)
	if rec.Code != 200 {
		t.Fatalf("allocate = %d %s", rec.Code, rec.Body.String())
	}
	if status, payment, _, queue, _, _ := orderRow(t, pool, "q2"); status != "queued" || payment != "verified" || queue == nil {
		t.Fatalf("pesanan baru belum masuk antrean: %s %s %v", status, payment, queue)
	}
	if status, _, _, _, _, _ := orderRow(t, pool, "q1"); status != "expired" {
		t.Fatalf("pesanan lama berubah: %s", status)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/staff/refunds/"+refundID+"/allocate", cashier, `{"order_id":"q2"}`); rec.Code != 409 {
		t.Fatalf("alokasi ulang = %d", rec.Code)
	}
}
