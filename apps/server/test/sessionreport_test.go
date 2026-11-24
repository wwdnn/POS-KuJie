package test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

// closeShift stops orders, counts the drawer and closes s1 through the real endpoints.
func closeShift(t *testing.T, app *fiber.App, admin string) {
	t.Helper()
	if code, b := sessionAct(t, app, admin, "p7-stop", "session.stop_orders", map[string]any{"session_id": "s1", "expected_version": 1}); code != 200 {
		t.Fatalf("stop = %d %s", code, b)
	}
	cid := finalCount(t, app, admin, 100000)
	if code, b := closeBody(t, app, admin, "s1", `{"final_count_id":"`+cid+`","declared_paper_entries_complete":true}`); code != 200 {
		t.Fatalf("close = %d %s", code, b)
	}
}

// lama: TestP7HistoryAdminOnly
func TestHistoryAdminOnly(t *testing.T) {
	app, admin, cashier := cashApp(t)
	_, c := do(t, app, "GET", "/api/v1/staff/history?session_id=s1", cashier, "")
	if code, _ := do(t, app, "GET", "/api/v1/staff/history?session_id=s1", cashier, ""); code != 403 || !strings.Contains(c, "FORBIDDEN") {
		t.Fatalf("cashier history = %s", c)
	}
	code, b := do(t, app, "GET", "/api/v1/staff/history?session_id=s1", admin, "")
	if code != 200 || !strings.Contains(b, "cash_movements") {
		t.Fatalf("history = %d %s", code, b)
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/history?session_id=nope", admin, ""); code != 404 || !strings.Contains(b, "NOT_FOUND") {
		t.Fatalf("missing = %d %s", code, b)
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/history", admin, ""); code != 400 || !strings.Contains(b, "INVALID_INPUT") {
		t.Fatalf("no session = %d %s", code, b)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/history?session_id=s1", "", ""); code != 401 {
		t.Fatalf("anonymous = %d", code)
	}
}

// lama: TestP7ExportIsQueuedClosedOnlyAndIdempotent (sheets itself is T107: the worker sends, not the request)
func TestExportIsQueuedClosedOnlyAndIdempotent(t *testing.T) {
	app, admin, cashier := cashApp(t)
	url := "/api/v1/admin/sessions/s1/export"
	if code, b := do(t, app, "POST", url, admin, ""); code != 409 || !strings.Contains(b, "SESSION_NOT_CLOSED") {
		t.Fatalf("export open = %d %s", code, b)
	}
	closeShift(t, app, admin)
	for i := 0; i < 2; i++ {
		if code, b := do(t, app, "POST", url, admin, ""); code != 202 || !strings.Contains(b, `"queued":true`) {
			t.Fatalf("export = %d %s", code, b)
		}
	}
	if n := count(t, `select count(*) from outbox_jobs where id='export:s1' and kind='sheets.export'`); n != 1 {
		t.Fatalf("outbox jobs = %d", n)
	}
	var payload string
	if err := db.Raw(`select payload::text from outbox_jobs where id='export:s1'`).Row().Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var p struct {
		SessionID string         `json:"session_id"`
		Report    map[string]any `json:"report"`
	}
	if json.Unmarshal([]byte(payload), &p) != nil || p.SessionID != "s1" || p.Report["cash_movements"] == nil {
		t.Fatalf("payload = %s", payload)
	}
	if code, b := do(t, app, "POST", url, cashier, ""); code != 403 || !strings.Contains(b, "Hanya admin dapat mengekspor sesi.") {
		t.Fatalf("cashier export = %d %s", code, b)
	}
	if code, b := do(t, app, "POST", "/api/v1/admin/sessions/nope/export", admin, ""); code != 404 || !strings.Contains(b, "NOT_FOUND") {
		t.Fatalf("missing = %d %s", code, b)
	}
}

func sessionRefundSetup(t *testing.T) (*fiber.App, string, string) {
	t.Helper()
	app := orderApp(t)
	admin, cashier := loginAsBoth(t, app)
	cashSale(t, app, cashier, "order-1")
	var pay string
	if err := db.Raw(`select id from payments where order_id='order-1'`).Row().Scan(&pay); err != nil {
		t.Fatal(err)
	}
	return app, admin, pay
}

// lama: TestQueryPairsSessionPaymentsWithRefunds (SessionMoney = history payments+refunds; RefundsForOrder = /orders/:id/refunds)
func TestHistoryPairsSessionPaymentsWithRefunds(t *testing.T) {
	app, admin, pay := sessionRefundSetup(t)
	exec(t, `insert into refunds(id,order_id,source_payment_id,status,reason,amount_rp,created_by,version)
		values('refund-1','order-1',?,'pending_return','kelebihan bayar',5000,'cashier',1)`, pay)
	exec(t, `insert into refund_disbursements(id,refund_id,method,amount_rp,actor_id,actor_role,reference,created_at)
		values('disb-1','refund-1','cash',5000,'cashier','cashier','tunai',now())`)
	code, b := do(t, app, "GET", "/api/v1/staff/history?session_id=s1", admin, "")
	if code != 200 {
		t.Fatalf("history = %d %s", code, b)
	}
	var out struct {
		Data struct {
			Payments []map[string]any `json:"payments"`
			Refunds  []map[string]any `json:"refunds"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(b), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data.Payments) != 1 || len(out.Data.Refunds) != 1 {
		t.Fatalf("pasangan uang masuk/keluar salah: %d %d", len(out.Data.Payments), len(out.Data.Refunds))
	}
	r := out.Data.Refunds[0]
	if r["marked_done"] != true || r["done_method"] != "cash" || r["done_by"] != "cashier" {
		t.Fatalf("jejak pembayaran refund hilang: %+v", r)
	}
	code, b = do(t, app, "GET", "/api/v1/staff/orders/order-1/refunds", admin, "")
	if code != 200 || !strings.Contains(b, `"refund_id":"refund-1"`) {
		t.Fatalf("refund per pesanan salah: %d %s", code, b)
	}
}

// lama: TestQueryKeepsUnpaidRefundOpen
func TestRefundWithoutPayoutStaysOpen(t *testing.T) {
	app, admin, _ := sessionRefundSetup(t)
	exec(t, `insert into refunds(id,order_id,status,reason,amount_rp,created_by,version)
		values('refund-1','order-1','pending_return','kelebihan bayar',5000,'cashier',1)`)
	for _, url := range []string{"/api/v1/staff/orders/order-1/refunds", "/api/v1/staff/history?session_id=s1"} {
		code, b := do(t, app, "GET", url, admin, "")
		if code != 200 || !strings.Contains(b, `"marked_done":false`) || !strings.Contains(b, `"done_at":"0001-01-01T00:00:00Z"`) {
			t.Fatalf("refund belum dibayar terlihat selesai: %s %d %s", url, code, b)
		}
	}
}
