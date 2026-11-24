package test

import "testing"

// lama: TestPaymentReferenceUniqueAcrossAccounts (FR33: same reference rejected even on another receiving account)
func TestPaymentReferenceUniqueAcrossAccounts(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	act(t, app, cashier, "a1", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "A"))
	act(t, app, cashier, "a2", "order.create_qris_sale", qrisSale("q2", qrisSaleTotal, "B"))
	verifyQRIS(t, app, cashier, "q1", "dup", 0, 200)
	if err := db.Exec(`insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,created_at,version)
		values('clash','q2','qris','verified',1,'other-account','dup',now(),1)`).Error; err == nil {
		t.Fatal("index must reject the same reference even on another account")
	}
	if err := db.Exec(`insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,created_at,version)
		values('ok','q2','qris','verified',1,'other-account','other-ref',now(),1)`).Error; err != nil {
		t.Fatalf("a different reference must pass: %v", err)
	}
}

// lama: TestVerifyQRISRejectsOrderMarkedNotFound
func TestVerifyRejectsOrderMarkedNotFound(t *testing.T) {
	app, _, cashier := cashApp(t)
	s := openT1(t, app)
	submit(t, app, s, "o1")
	claim(t, app, s, "o1")
	if code, b := do(t, app, "POST", "/api/v1/staff/orders/o1/mark-not-found", cashier, ""); code != 200 {
		t.Fatalf("mark = %d %s", code, b)
	}
	if res := verifyQRIS(t, app, cashier, "o1", "BANK-NF", 0, 0); res[:3] == "200" {
		t.Fatalf("verify of a not_found order accepted: %s", res)
	}
	if count(t, `select count(*) from payments where order_id='o1'`) != 0 {
		t.Fatal("payment written for not_found order")
	}
}
