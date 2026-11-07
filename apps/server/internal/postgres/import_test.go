package postgres

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func resetImportTest(t *testing.T, pool interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `truncate staff_users, cash_accounts, menu_categories, work_groups, option_groups, cafe_tables cascade`); err != nil {
		t.Fatal(err)
	}
}

func isolateImportTest(t *testing.T, pool interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}) {
	resetImportTest(t, pool)
	t.Cleanup(func() { resetImportTest(t, pool) })
}

func TestImportBackupBundlePreservesFinancialIdentityAndIsIdempotent(t *testing.T) {
	_, pool := openTransactionTest(t)
	isolateImportTest(t, pool)
	fixture := `{"bundle_version":"1","staff":{"users":{"cashier":{"user_id":"staff-1","username":"cashier","name":"Kasir","role":"cashier","active":true,"password_hash":"hash"}},"sessions":{"session-1":{"session_id":"session-1","status":"active_accepting","cash_account_id":"drawer","physical_amount_rp":50000,"opened_at":"2026-11-06T08:00:00Z","version":1}},"current_session":"session-1","categories":{"drinks":{"category_id":"drinks","name":"Minuman","active":true,"version":1}},"work_groups":{"bar":{"group_id":"bar","name":"Bar","active":true,"version":1}},"menus":{"coffee":{"menu_id":"coffee","category_id":"drinks","work_group_id":"bar","name":"Kopi","price_rp":18000,"active":true,"available":true,"version":1}},"option_groups":{},"tables":{}},"orders":{"customer_sessions":{},"orders":{"order-1":{"order_id":"order-1","order_code":"P-00001","operational_session_id":"session-1","service_type":"dine_in","order_status":"queued","payment_status":"verified","items":[{"item_id":"item-1","menu_id":"coffee","name":"Kopi","work_group_id":"bar","quantity":1,"unit_price_rp":18000,"line_total_rp":18000}],"total_due_rp":18000,"paid_rp":20000,"remaining_due_rp":0,"queue_number":7,"version":2}},"payments":{"order-1":[{"payment_id":"payment-1","order_id":"order-1","method":"qris","amount_rp":20000,"provider_reference":"ref-1","receiving_account_key":"main","verified_by_id":"staff-1","verified_at":"2026-11-06T08:10:00Z"}]},"refunds":{"order-1":[{"refund_id":"refund-1","order_id":"order-1","amount_rp":2000,"reason":"lebih bayar","status":"pending_return","created_by":"staff-1"}]}},"cash":{"accounts":{"drawer":{"cash_account_id":"drawer","name":"Laci","balance_rp":50000,"version":1}},"movements":[{"movement_id":"movement-1","account_id":"drawer","operational_session_id":"session-1","direction":"in","amount_rp":50000,"kind":"opening","reason":"opening","recorded_by":"staff-1","role":"cashier","occurred_at":"2026-11-06T08:00:00Z"}],"transfers":{},"counts":[]}}`
	first, err := ImportBackupBundle(context.Background(), pool, strings.NewReader(fixture))
	if err != nil {
		t.Fatal(err)
	}
	second, err := ImportBackupBundle(context.Background(), pool, strings.NewReader(fixture))
	if err != nil {
		t.Fatal(err)
	}
	if first.Orders != 1 || first.PaymentsRp != 20000 || first.RefundsRp != 2000 || first.CashNetRp != 50000 || second != first {
		t.Fatalf("first=%+v second=%+v", first, second)
	}
	var queue int64
	var reference string
	if err := pool.QueryRow(context.Background(), `select o.queue_number,p.provider_reference from orders o join payments p on p.order_id=o.id where o.id='order-1'`).Scan(&queue, &reference); err != nil {
		t.Fatal(err)
	}
	if queue != 7 || reference != "ref-1" {
		t.Fatalf("queue=%d reference=%s", queue, reference)
	}
}
