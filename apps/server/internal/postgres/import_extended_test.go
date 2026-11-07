package postgres

import (
	"context"
	"strings"
	"testing"
)

func TestImportBackupBundlePreservesRelationsAndAudit(t *testing.T) {
	_, pool := openTransactionTest(t)
	isolateImportTest(t, pool)
	fixture := `{
		"bundle_version":"1",
		"staff":{
			"users":{"admin":{"user_id":"admin-1","username":"admin","name":"Admin","role":"admin","active":true,"password_hash":"hash"}},
			"sessions":{"session-1":{"session_id":"session-1","status":"closed","cash_account_id":"drawer","opened_at":"2026-11-06T08:00:00Z","version":1}},
			"categories":{"food":{"category_id":"food","name":"Makanan","active":true,"version":1}},
			"work_groups":{"kitchen":{"group_id":"kitchen","name":"Dapur","active":true,"version":1}},
			"menus":{"noodle":{"menu_id":"noodle","category_id":"food","work_group_id":"kitchen","name":"Mi","price_rp":10000,"active":true,"available":true,"option_group_ids":["spice"],"version":1}},
			"option_groups":{"spice":{"group_id":"spice","name":"Pedas","min":1,"max":1,"required":true,"options":[{"option_id":"hot","name":"Pedas","price_rp":1000,"active":true}],"version":1}},
			"tables":{"table-1":{"table_id":"table-1","name":"Meja 1","code":"qr-secret","active":true,"version":1}}
		},
		"orders":{
			"customer_sessions":{"customer-1":{"ID":"customer-1","TableID":"table-1","Token":"customer-secret"}},
			"orders":{"order-1":{"order_id":"order-1","order_code":"P-00001","operational_session_id":"session-1","service_type":"dine_in","order_status":"completed","payment_status":"verified","items":[{"item_id":"item-1","menu_id":"noodle","name":"Mi","work_group_id":"kitchen","quantity":1,"options":[{"group_id":"spice","group_name":"Pedas","option_id":"hot","name":"Pedas","price_rp":1000}],"unit_price_rp":11000,"line_total_rp":11000}],"total_due_rp":11000,"paid_rp":11000,"remaining_due_rp":0,"queue_number":9,"version":2}},
			"orders_by_session":{"customer-1":["order-1"]},
			"payments":{"order-1":[{"payment_id":"payment-1","order_id":"order-1","method":"cash","amount_rp":11000,"verified_by_id":"admin-1","verified_at":"2026-11-06T08:10:00Z"}]},
			"refunds":{"order-1":[{"refund_id":"refund-1","order_id":"order-1","amount_rp":1000,"reason":"koreksi","status":"done","created_by":"admin-1","marked_done":true,"done_by":"admin-1","done_at":"2026-11-06T08:20:00Z","done_method":"cash","done_ref":"manual-1"}]}
		},
		"cash":{
			"accounts":{"drawer":{"cash_account_id":"drawer","name":"Laci","balance_rp":10000,"version":1},"safe":{"cash_account_id":"safe","name":"Brankas","balance_rp":1000,"version":1}},
			"movements":[{"movement_id":"movement-1","account_id":"drawer","operational_session_id":"session-1","direction":"in","amount_rp":11000,"kind":"payment_cash","reason":"bayar","recorded_by":"admin-1","role":"admin","occurred_at":"2026-11-06T08:10:00Z"}],
			"transfers":{"transfer-1":{"transfer_id":"transfer-1","source_account_id":"drawer","destination_account_id":"safe","amount_rp":1000,"reason":"setor","recorded_by":"admin-1","role":"admin","created_at":"2026-11-06T08:15:00Z"}},
			"counts":[{"count_id":"count-1","account_id":"drawer","operational_session_id":"session-1","physical_amount_rp":10000,"expected_amount_rp":10000,"difference_rp":0,"counted_by":"admin-1","created_at":"2026-11-06T08:30:00Z"}]
		}
	}`
	report, err := ImportBackupBundle(context.Background(), pool, strings.NewReader(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if report.OrderDifference != 0 || report.PaymentDifferenceRp != 0 || report.RefundDifferenceRp != 0 || report.CashDifferenceRp != 0 || report.CustomerSessions != 1 || report.CashTransfers != 1 || report.CashCounts != 1 {
		t.Fatalf("report=%+v", report)
	}
	var customerID, optionID, refundActor, refundReference string
	if err := pool.QueryRow(context.Background(), `select o.customer_session_id,io.option_id,d.actor_id,d.reference from orders o join order_items i on i.order_id=o.id join order_item_options io on io.order_item_id=i.id join refunds r on r.order_id=o.id join refund_disbursements d on d.refund_id=r.id where o.id='order-1'`).Scan(&customerID, &optionID, &refundActor, &refundReference); err != nil {
		t.Fatal(err)
	}
	if customerID != "customer-1" || optionID != "hot" || refundActor != "admin-1" || refundReference != "manual-1" {
		t.Fatalf("customer=%s option=%s actor=%s reference=%s", customerID, optionID, refundActor, refundReference)
	}
}
