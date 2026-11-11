package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

// truncateAllTest wipes every data table in one statement so one test's
// leftovers can never masquerade as another test's seed. Settings are a
// singleton row, so they are reset rather than deleted.
func truncateAllTest(t *testing.T, pool dbExecutor) {
	t.Helper()
	wipe := func() {
		if _, err := pool.Exec(context.Background(), `truncate
			audit_log, outbox_jobs, change_log, processed_actions, print_attempts, print_jobs,
			cash_transfers, cash_counts, cash_ledger_entries, refund_disbursements, refund_items, refunds,
			work_dispatches, emergency_notes, order_corrections,
			fulfillment_records, work_requirements, payment_verifications, payments,
			order_item_options, order_items, orders, customer_sessions, cafe_tables,
			menu_option_group_links, menu_options, option_groups, menu_items, media_objects, work_groups, menu_categories,
			operational_sessions, cash_accounts, login_attempts, staff_sessions, staff_users
			restart identity cascade`); err != nil {
			t.Fatal(err)
		}
		// publication_state and cash_settings are singleton rows the schema
		// seeds once; reset them instead of deleting them.
		pool.Exec(context.Background(), `update publication_state set position=0`)
		pool.Exec(context.Background(), `update cash_settings set cash_rounding_mode='none', rounding_multiple_rp=0, takeaway_fee_rp=$1, revision=1 where id=true`, domain.TakeawayFeeRp)
	}
	wipe()
	t.Cleanup(wipe)
}

func cashSaleFixture(t *testing.T) (*application.CashSaleService, *application.SettingsService, *pgxpool.Pool) {
	t.Helper()
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	_, err := pool.Exec(context.Background(), `
		insert into staff_users(id,username,name,role,password_hash) values('staff-1','kasir','Kasir','cashier','hash');
		insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
		insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('session-1','active_accepting','drawer',now(),1);
		insert into cafe_tables(id,name,qr_token_hash,version) values('table-1','Meja 1',decode('01','hex'),1);
		insert into menu_categories(id,name,version) values('cat-1','Kopi',1);
		insert into work_groups(id,name,version) values('bar','Bar',1);
		insert into menu_items(id,category_id,work_group_id,name,price_rp,version) values('menu-1','cat-1','bar','Kopi',18000,1);
		insert into cash_ledger_entries(id,cash_account_id,operational_session_id,direction,amount_rp,kind,reason,actor_id,actor_role)
			values('opening','drawer','session-1','in',100000,'opening','opening','staff-1','cashier')`)
	if err != nil {
		t.Fatal(err)
	}
	return application.NewCashSaleService(runner, NewCashSaleRepository(runner)),
		application.NewSettingsService(runner, NewSettingsRepository(runner)), pool
}

func sampleCashSale(orderID string) application.CashSaleCommand {
	return application.CashSaleCommand{
		OrderID: orderID, PaymentID: "payment-" + orderID, MovementID: "movement-" + orderID,
		ServiceType: domain.DineIn, Items: []application.CashSaleItem{{ItemID: "item-" + orderID, MenuID: "menu-1", Quantity: 2}},
		AcceptedTotalRp: 36000, CashTenderedRp: 50000, ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
	}
}

func TestCashSaleCommitsOrderPaymentAndDrawerTogether(t *testing.T) {
	service, _, pool := cashSaleFixture(t)
	result, err := service.RecordSale(context.Background(), sampleCashSale("order-1"))
	if err != nil {
		t.Fatal(err)
	}
	if result.Order.Status != domain.OrderQueued || result.Order.Payment != domain.PaymentVerified {
		t.Fatalf("pesanan tidak langsung masuk antrean: %+v", result.Order)
	}
	if result.Order.QueueNumber != 1 || result.Order.Code == "" {
		t.Fatalf("nomor antrean/kode salah: %+v", result.Order)
	}
	if result.Payment.CashChangeRp != 14000 || result.Movement.AmountRp != 36000 {
		t.Fatalf("kembalian/kas salah: payment=%+v movement=%+v", result.Payment, result.Movement)
	}
	var orders, payments, movements, work int
	if err := pool.QueryRow(context.Background(), `select (select count(*) from orders where id='order-1' and source='counter'),
		(select count(*) from payments where order_id='order-1'),
		(select count(*) from cash_ledger_entries where payment_id='payment-order-1'),
		(select count(*) from work_requirements where order_id='order-1')`).Scan(&orders, &payments, &movements, &work); err != nil {
		t.Fatal(err)
	}
	if orders != 1 || payments != 1 || movements != 1 || work != 1 {
		t.Fatalf("orders=%d payments=%d movements=%d work=%d", orders, payments, movements, work)
	}
}

// Kasir menekan dua kali atau aksi offline dikirim ulang: uang tidak boleh
// tercatat dua kali.
func TestCashSaleRejectsDuplicateOrderID(t *testing.T) {
	service, _, pool := cashSaleFixture(t)
	if _, err := service.RecordSale(context.Background(), sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RecordSale(context.Background(), sampleCashSale("order-1")); !errors.Is(err, application.ErrDuplicateCashSale) {
		t.Fatalf("pengiriman ulang tidak ditolak: %v", err)
	}
	var movements int64
	if err := pool.QueryRow(context.Background(), `select coalesce(sum(amount_rp),0) from cash_ledger_entries where kind='payment_cash'`).Scan(&movements); err != nil {
		t.Fatal(err)
	}
	if movements != 36000 {
		t.Fatalf("kas terhitung dua kali: %d", movements)
	}
}

func TestCashSaleRejectsTenderBelowTotal(t *testing.T) {
	service, _, pool := cashSaleFixture(t)
	command := sampleCashSale("order-1")
	command.CashTenderedRp = 35000
	if _, err := service.RecordSale(context.Background(), command); !errors.Is(err, application.ErrDrawerShort) {
		t.Fatalf("uang kurang tidak ditolak: %v", err)
	}
	var orders int
	if err := pool.QueryRow(context.Background(), `select count(*) from orders`).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if orders != 0 {
		t.Fatalf("pesanan gagal tetap tersimpan: %d", orders)
	}
}

func TestCashSaleRejectsRepriceAndStalePolicy(t *testing.T) {
	service, _, _ := cashSaleFixture(t)
	stale := sampleCashSale("order-1")
	stale.AcceptedTotalRp = 30000
	if _, err := service.RecordSale(context.Background(), stale); !errors.Is(err, application.ErrRepriceRequired) {
		t.Fatalf("total beda tidak ditolak: %v", err)
	}
	policy := sampleCashSale("order-2")
	policy.PolicyRevision = 99
	if _, err := service.RecordSale(context.Background(), policy); !errors.Is(err, application.ErrStaleCashPolicy) {
		t.Fatalf("revisi kebijakan basi tidak ditolak: %v", err)
	}
}

func TestCashSaleAppliesRoundingFromSettings(t *testing.T) {
	service, settings, pool := cashSaleFixture(t)
	updated, err := settings.Update(context.Background(), domain.RoundingSettings{Mode: "up", MultipleRp: 5000, TakeawayFeeRp: domain.TakeawayFeeRp})
	if err != nil {
		t.Fatal(err)
	}
	command := sampleCashSale("order-1")
	command.PolicyRevision = updated.Revision
	result, err := service.RecordSale(context.Background(), command)
	if err != nil {
		t.Fatal(err)
	}
	if result.Order.TotalRp != 40000 || result.Order.CashRounding == nil || result.Order.CashRounding.DeltaRp != 4000 {
		t.Fatalf("pembulatan tidak diterapkan: %+v", result.Order)
	}
	if result.Payment.AmountRp != 40000 || result.Payment.CashChangeRp != 10000 {
		t.Fatalf("pembayaran tidak mengikuti pembulatan: %+v", result.Payment)
	}
	var mode string
	var before, delta int64
	if err := pool.QueryRow(context.Background(), `select rounding_mode,rounding_before_rp,rounding_delta_rp from orders where id='order-1'`).Scan(&mode, &before, &delta); err != nil {
		t.Fatal(err)
	}
	if mode != "up" || before != 36000 || delta != 4000 {
		t.Fatalf("jejak pembulatan tidak tersimpan: mode=%s before=%d delta=%d", mode, before, delta)
	}
}

// Dua kasir menutup transaksi bersamaan tidak boleh berbagi nomor antrean.
func TestCashSaleConcurrentSalesGetDistinctQueueNumbers(t *testing.T) {
	service, _, _ := cashSaleFixture(t)
	var wait sync.WaitGroup
	numbers := make(chan int64, 2)
	for _, id := range []string{"order-a", "order-b"} {
		wait.Add(1)
		go func(id string) {
			defer wait.Done()
			result, err := service.RecordSale(context.Background(), sampleCashSale(id))
			if err != nil {
				t.Error(err)
				return
			}
			numbers <- result.Order.QueueNumber
		}(id)
	}
	wait.Wait()
	close(numbers)
	seen := map[int64]bool{}
	for number := range numbers {
		if seen[number] {
			t.Fatalf("nomor antrean kembar: %d", number)
		}
		seen[number] = true
	}
	if len(seen) != 2 {
		t.Fatalf("antrean terkumpul=%d", len(seen))
	}
}

func TestCashPaymentSettlesExistingCounterOrder(t *testing.T) {
	service, _, pool := cashSaleFixture(t)
	if _, err := pool.Exec(context.Background(), `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,source,version)
		values('order-open','P-90001','session-1','dine_in','awaiting_payment','unpaid',36000,36000,36000,'counter',1)`); err != nil {
		t.Fatal(err)
	}
	result, err := service.RecordPayment(context.Background(), application.CashPaymentCommand{
		OrderID: "order-open", PaymentID: "payment-open", MovementID: "movement-open",
		CashTenderedRp: 50000, ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Order.Status != domain.OrderQueued || result.Order.RemainingDueRp != 0 || result.Payment.CashChangeRp != 14000 {
		t.Fatalf("pelunasan tidak benar: %+v %+v", result.Order, result.Payment)
	}
}

func TestCashPaymentKeepsTableOrdersQRISOnly(t *testing.T) {
	service, _, pool := cashSaleFixture(t)
	if _, err := pool.Exec(context.Background(), `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,source,version)
		values('order-table','P-90002','session-1','dine_in','awaiting_payment','unpaid',36000,36000,36000,'table',1)`); err != nil {
		t.Fatal(err)
	}
	_, err := service.RecordPayment(context.Background(), application.CashPaymentCommand{
		OrderID: "order-table", PaymentID: "payment-table", MovementID: "movement-table",
		CashTenderedRp: 36000, ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
	})
	if !errors.Is(err, application.ErrCashOnTableOrder) {
		t.Fatalf("pesanan meja menerima tunai: %v", err)
	}
}

func TestCashPaymentRecordsPartialSettlement(t *testing.T) {
	service, _, pool := cashSaleFixture(t)
	if _, err := pool.Exec(context.Background(), `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,source,version)
		values('order-part','P-90003','session-1','dine_in','awaiting_payment','unpaid',36000,36000,36000,'counter',1)`); err != nil {
		t.Fatal(err)
	}
	result, err := service.RecordPayment(context.Background(), application.CashPaymentCommand{
		OrderID: "order-part", PaymentID: "payment-part", MovementID: "movement-part",
		CashTenderedRp: 20000, ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Order.Payment != domain.PaymentPartial || result.Order.RemainingDueRp != 16000 || result.Order.QueueNumber != 0 {
		t.Fatalf("pembayaran sebagian salah: %+v", result.Order)
	}
}

// Cicilan tunai kedua yang kecil tidak boleh melunasi: yang dibandingkan adalah uang baru dengan sisa tagihan.
func TestCashPaymentSecondInstallmentDoesNotSettleEarly(t *testing.T) {
	service, _, pool := cashSaleFixture(t)
	if _, err := pool.Exec(context.Background(), `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,source,version)
		values('order-inst','P-90004','session-1','dine_in','awaiting_payment','unpaid',36000,36000,36000,'counter',1)`); err != nil {
		t.Fatal(err)
	}
	pay := func(id string, amount int64) application.CashSaleResult {
		r, err := service.RecordPayment(context.Background(), application.CashPaymentCommand{
			OrderID: "order-inst", PaymentID: "payment-" + id, MovementID: "movement-" + id,
			CashTenderedRp: amount, ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
		})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	pay("a", 20000)
	second := pay("b", 5000)
	if second.Order.Payment != domain.PaymentPartial || second.Order.RemainingDueRp != 11000 || second.Order.QueueNumber != 0 {
		t.Fatalf("cicilan kecil melunasi: %+v", second.Order)
	}
	third := pay("c", 11000)
	if third.Order.Payment != domain.PaymentVerified || third.Order.Status != domain.OrderQueued {
		t.Fatalf("pelunasan akhir salah: %+v", third.Order)
	}
}

func TestPublishOrderCarriesSource(t *testing.T) {
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
		insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('session-1','active_accepting','drawer',now(),1);
		insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,source,version)
		values('o-table','P-1','session-1','dine_in','awaiting_payment','unpaid',1000,1000,1000,'table',1),
		      ('o-counter','P-2','session-1','dine_in','awaiting_payment','unpaid',1000,1000,1000,'counter',1)`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"o-table", "o-counter"} {
		if err := runner.WithinTransaction(ctx, func(ctx context.Context) error { return runner.publishOrder(ctx, id) }); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[string]string{"o-table": "table", "o-counter": "counter"} {
		var got string
		if err := pool.QueryRow(ctx, `select payload->>'source' from change_log where entity_id=$1`, id).Scan(&got); err != nil || got != want {
			t.Errorf("%s source = %q %v, want %s", id, got, err, want)
		}
	}
}
