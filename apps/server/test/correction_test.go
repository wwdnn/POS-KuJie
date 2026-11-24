package test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func correct(t *testing.T, app *fiber.App, token, id, body string) (int, string) {
	t.Helper()
	return do(t, app, "POST", "/api/v1/staff/orders/"+id+"/corrections", token, body)
}

func paidSale(t *testing.T) (app *fiber.App, admin, cashier string) {
	t.Helper()
	app, admin, cashier = cashApp(t)
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "A"))
	verifyQRIS(t, app, cashier, "q1", "BANK-1", 0, 200)
	return
}

// lama: TestMarkPaymentNotFoundKeepsOrderAliveWithAccessWindow + TestMarkPaymentNotFoundRefusesOrderNotUnderReview
func TestMarkNotFoundKeepsOrderAliveAndRefusesOtherStates(t *testing.T) {
	app, _, cashier := cashApp(t)
	s := openT1(t, app)
	submit(t, app, s, "o1")
	claim(t, app, s, "o1")
	code, b := do(t, app, "POST", "/api/v1/staff/orders/o1/mark-not-found", cashier, "")
	if code != 200 || !strings.Contains(b, `"payment_status":"not_found"`) || strings.Contains(b, `"order_status":"cancelled"`) || !strings.Contains(b, `"version":3`) && !strings.Contains(b, `"version":2`) {
		t.Fatalf("mark = %d %s", code, b)
	}
	if n := count(t, `select count(*) from orders where id='o1' and access_until > now() + interval '4 hours'`); n != 1 {
		t.Fatal("guest lost the window to show proof")
	}
	// a paid (queued) order is not under review
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "A"))
	verifyQRIS(t, app, cashier, "q1", "BANK-1", 0, 200)
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/q1/mark-not-found", cashier, ""); code != 409 {
		t.Fatalf("mark paid order = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/ghost/mark-not-found", cashier, ""); code != 404 {
		t.Fatalf("mark ghost = %d", code)
	}
}

// lama: TestCancelRequiresPaymentMarkedNotFoundAndAReason
func TestCancelRequiresMarkedNotFoundAndAReason(t *testing.T) {
	app, _, cashier := cashApp(t)
	s := openT1(t, app)
	submit(t, app, s, "o1")
	claim(t, app, s, "o1")
	cancel := func(body string) (int, string) {
		return do(t, app, "POST", "/api/v1/staff/orders/o1/cancel-not-found", cashier, body)
	}
	if code, _ := cancel(`{"reason":"tamu pergi"}`); code != 409 {
		t.Fatalf("cancel before mark = %d", code)
	}
	do(t, app, "POST", "/api/v1/staff/orders/o1/mark-not-found", cashier, "")
	if code, _ := cancel(`{"reason":""}`); code != 400 {
		t.Fatalf("cancel without reason = %d", code)
	}
	if code, b := cancel(`{"reason":"tamu pergi"}`); code != 200 || !strings.Contains(b, `"order_status":"cancelled"`) || !strings.Contains(b, "tamu pergi") {
		t.Fatalf("cancel = %d %s", code, b)
	}
	if n := count(t, `select count(*) from orders where id='o1' and cancel_reason='tamu pergi'`); n != 1 {
		t.Fatal("cancel reason not stored")
	}
	// bug lama: cancel kedua mengembalikan 200 dan menimpa alasan; sekarang 409 dan alasan pertama tetap
	if code, _ := cancel(`{"reason":"alasan lain"}`); code != 409 {
		t.Fatalf("second cancel = %d", code)
	}
	if n := count(t, `select count(*) from orders where id='o1' and cancel_reason='tamu pergi'`); n != 1 {
		t.Fatal("second cancel overwrote the reason")
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/ghost/cancel-not-found", cashier, `{"reason":"x"}`); code != 404 {
		t.Fatalf("cancel ghost = %d", code)
	}
}

// lama: TestCorrectionAdminOnly + TestCheaperReplacementCreatesTheRefundItOwes
func TestCorrectionAdminOnlyAndCheaperReplacementCreatesRefund(t *testing.T) {
	app, admin, cashier := paidSale(t)
	body := `{"reason":"item habis","kind":"item_replacement_cheaper","amount_rp":5000}`
	if code, _ := correct(t, app, cashier, "q1", body); code != 403 {
		t.Fatalf("cashier correction = %d", code)
	}
	if code, b := correct(t, app, admin, "q1", body); code != 201 || !strings.Contains(b, `"amount_rp":5000`) {
		t.Fatalf("admin correction = %d %s", code, b)
	}
	if n := count(t, `select count(*) from refunds where order_id='q1' and amount_rp=5000 and status='pending_return'`); n != 1 {
		t.Fatal("refund the correction owes is missing")
	}
	if n := count(t, `select count(*) from order_corrections c join refunds r on r.id=c.refund_id where c.order_id='q1'`); n != 1 {
		t.Fatal("correction not linked to its refund")
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/orders/q1/refunds", admin, ""); code != 200 || !strings.Contains(b, `"pending_return"`) {
		t.Fatalf("refunds = %d %s", code, b)
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/orders/q1/corrections", cashier, ""); code != 200 || !strings.Contains(b, "item habis") {
		t.Fatalf("list = %d %s", code, b)
	}
}

// lama: TestCorrectionRejectsBadShapesAndUnpaidOrders + TestPricierReplacementRejectsUnpaidOrder
func TestCorrectionRejectsBadShapesAndUnpaidOrders(t *testing.T) {
	app, admin, _ := paidSale(t)
	for name, body := range map[string]string{
		"note with money":   `{"reason":"c","kind":"note","amount_rp":5000}`,
		"cheaper no amount": `{"reason":"c","kind":"item_replacement_cheaper","amount_rp":0}`,
		"unknown kind":      `{"reason":"c","kind":"apa-saja"}`,
		"no reason":         `{"kind":"note"}`,
	} {
		if code, b := correct(t, app, admin, "q1", body); code != 400 {
			t.Errorf("%s = %d %s", name, code, b)
		}
	}
	act(t, app, admin, "a2", "order.create_qris_sale", qrisSale("q2", qrisSaleTotal, "B")) // unpaid
	for _, kind := range []string{"note", "item_replacement_pricier"} {
		amount := 0
		if kind != "note" {
			amount = 4000
		}
		if code, _ := correct(t, app, admin, "q2", fmt.Sprintf(`{"reason":"c","kind":%q,"amount_rp":%d}`, kind, amount)); code != 409 {
			t.Errorf("%s on unpaid order = %d", kind, code)
		}
	}
	if code, _ := correct(t, app, admin, "ghost", `{"reason":"c","kind":"note"}`); code != 404 {
		t.Fatalf("ghost = %d", code)
	}
	if n := count(t, `select count(*) from order_corrections`); n != 0 {
		t.Fatalf("refused corrections stored: %d", n)
	}
}

// lama: TestPricierReplacementBillsDifferenceOnSameOrder (FR52)
func TestPricierReplacementBillsDifferenceOnSameOrder(t *testing.T) {
	app, admin, cashier := paidSale(t)
	var queue int
	_ = db.Raw(`select queue_number from orders where id='q1'`).Row().Scan(&queue)
	if code, b := correct(t, app, admin, "q1", `{"reason":"tukar ke menu lebih mahal","kind":"item_replacement_pricier","amount_rp":4000}`); code != 201 {
		t.Fatalf("pricier = %d %s", code, b)
	}
	if n := count(t, fmt.Sprintf(`select count(*) from orders where id='q1' and order_status='queued' and payment_status='partial' and total_rp=%d and remaining_due_rp=4000 and queue_number=%d`, qrisSaleTotal+4000, queue)); n != 1 {
		t.Fatal("difference not billed on the same order")
	}
	if n := count(t, `select count(*) from refunds where order_id='q1'`); n != 0 {
		t.Fatal("pricier replacement created a refund")
	}
	// the kitchen finishes first; the order is not complete while the difference is unpaid
	exec(t, `update work_requirements set completed_quantity=required_quantity, delivered_quantity=required_quantity where order_id='q1'`)
	if code, b := act(t, app, cashier, "pay-diff", "payment.record_cash", `{"order_id":"q1","cash_tendered_rp":4000}`); code != 200 {
		t.Fatalf("pay difference = %d %s", code, b)
	}
	if n := count(t, fmt.Sprintf(`select count(*) from orders where id='q1' and order_status='completed' and payment_status='verified' and remaining_due_rp=0 and queue_number=%d`, queue)); n != 1 {
		status, payment, _ := orderRow(t, "q1")
		t.Fatalf("after paying difference: %s %s", status, payment)
	}
}

// lama: TestConcurrentCorrectionsNeverRefundMoreThanPaid
func TestConcurrentCorrectionsNeverRefundMoreThanPaid(t *testing.T) {
	app, admin, _ := paidSale(t)
	const body = `{"reason":"item habis","kind":"item_replacement_cheaper","amount_rp":13000}`
	codes := make(chan int, 8)
	for i := 0; i < 8; i++ {
		go func() { c, _ := correct(t, app, admin, "q1", body); codes <- c }()
	}
	created, conflict := 0, 0
	for i := 0; i < 8; i++ {
		switch c := <-codes; c {
		case 201:
			created++
		case 409:
			conflict++
		default:
			t.Fatalf("unexpected status %d", c)
		}
	}
	// 52000 paid: four refunds of 13000 fit, the rest must be refused.
	if created != 4 || conflict != 4 {
		t.Fatalf("created=%d conflict=%d", created, conflict)
	}
	if n := count(t, `select coalesce(sum(amount_rp),0) from refunds where order_id='q1'`); n != qrisSaleTotal {
		t.Fatalf("refunds sum = %d, paid %d", n, qrisSaleTotal)
	}
}
