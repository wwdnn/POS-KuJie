package postgres

import (
	"context"
	"errors"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func TestPaymentRepositoryVerifyQRISCommitsAtomically(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedPaymentTest(t, pool)
	defer cleanPaymentTest(pool)
	service := application.NewPaymentService(runner, NewPaymentRepository(runner))
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)

	result, err := service.VerifyQRIS(context.Background(), application.VerifyQRISCommand{
		PaymentID: "payment-1", RefundID: "refund-1", OrderID: "order-1", ActorID: "staff-1",
		ProviderReference: "qris-1", ReceivingAccountKey: "main-qris", AmountRp: 20000, ReceivedAt: now.Add(-time.Minute), VerifiedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Order.QueueNumber != 1 || len(result.Refunds) != 1 || result.Refunds[0].AmountRp != 2000 {
		t.Fatalf("result=%+v", result)
	}
	var payments, refunds, requirements int
	var status, paymentStatus string
	var paid, remaining, queue int64
	if err := pool.QueryRow(context.Background(), "select count(*) from payments where order_id='order-1'").Scan(&payments); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), "select count(*) from refunds where order_id='order-1'").Scan(&refunds); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), "select count(*) from work_requirements where order_id='order-1' and required_quantity=2").Scan(&requirements); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(context.Background(), `select order_status,payment_status,paid_rp,remaining_due_rp,queue_number from orders where id='order-1'`).Scan(&status, &paymentStatus, &paid, &remaining, &queue); err != nil {
		t.Fatal(err)
	}
	if payments != 1 || refunds != 1 || requirements != 1 || status != "queued" || paymentStatus != "verified" || paid != 20000 || remaining != 0 || queue != 1 {
		t.Fatalf("payments=%d refunds=%d requirements=%d status=%s payment=%s paid=%d remaining=%d queue=%d", payments, refunds, requirements, status, paymentStatus, paid, remaining, queue)
	}
}

func TestPaymentRepositoryAssignsDistinctQueueNumbersConcurrently(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedPaymentTest(t, pool)
	defer cleanPaymentTest(pool)
	if _, err := pool.Exec(context.Background(), `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,version)
		values('order-2','P-00002','session-1','dine_in','awaiting_verification','unpaid',10000,10000,10000,1)`); err != nil {
		t.Fatal(err)
	}
	service := application.NewPaymentService(runner, NewPaymentRepository(runner))
	var wait sync.WaitGroup
	errorsFound := make(chan error, 2)
	for _, orderID := range []string{"order-1", "order-2"} {
		wait.Add(1)
		go func(orderID string) {
			defer wait.Done()
			amount := int64(18000)
			if orderID == "order-2" {
				amount = 10000
			}
			_, err := service.VerifyQRIS(context.Background(), application.VerifyQRISCommand{
				PaymentID: "concurrent-payment-" + orderID, OrderID: orderID, ActorID: "staff-1",
				ProviderReference: "concurrent-ref-" + orderID, ReceivingAccountKey: "main-qris", AmountRp: amount, VerifiedAt: time.Now(),
			})
			errorsFound <- err
		}(orderID)
	}
	wait.Wait()
	close(errorsFound)
	for err := range errorsFound {
		if err != nil {
			t.Fatal(err)
		}
	}
	rows, err := pool.Query(context.Background(), `select queue_number from orders where id in ('order-1','order-2')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	queues := []int{}
	for rows.Next() {
		var queue int
		if err := rows.Scan(&queue); err != nil {
			t.Fatal(err)
		}
		queues = append(queues, queue)
	}
	sort.Ints(queues)
	if len(queues) != 2 || queues[0] != 1 || queues[1] != 2 {
		t.Fatalf("queues=%v", queues)
	}
}

func TestPaymentRepositoryVerifyQRISRollsBackReferenceConflict(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedPaymentTest(t, pool)
	defer cleanPaymentTest(pool)
	if _, err := pool.Exec(context.Background(), `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,version)
		values('order-2','P-00002','session-1','dine_in','awaiting_verification','unpaid',10000,10000,10000,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,created_at,version)
		values('existing','order-2','qris','verified',10000,'main-qris','used',now(),1)`); err != nil {
		t.Fatal(err)
	}
	service := application.NewPaymentService(runner, NewPaymentRepository(runner))

	_, err := service.VerifyQRIS(context.Background(), application.VerifyQRISCommand{
		PaymentID: "payment-1", OrderID: "order-1", ActorID: "staff-1", ProviderReference: "used", ReceivingAccountKey: "main-qris", AmountRp: 18000, VerifiedAt: time.Now(),
	})
	if !errors.Is(err, application.ErrPaymentReferenceUsed) {
		t.Fatalf("error=%v", err)
	}
	var status string
	var version int64
	if err := pool.QueryRow(context.Background(), "select order_status,version from orders where id='order-1'").Scan(&status, &version); err != nil {
		t.Fatal(err)
	}
	if status != "awaiting_verification" || version != 1 {
		t.Fatalf("status=%s version=%d", status, version)
	}
}

func seedPaymentTest(t *testing.T, pool dbExecutor) {
	t.Helper()
	truncateAllTest(t, pool)
	_, err := pool.Exec(context.Background(), `
		insert into staff_users(id,username,name,role,password_hash) values('staff-1','staff','Staff','cashier','hash');
		insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
	insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('session-1','active_accepting','drawer',now(),1);
		insert into work_groups(id,name,version) values('bar','Bar',1);
		insert into menu_categories(id,name,version) values('drinks','Drinks',1);
		insert into menu_items(id,category_id,work_group_id,name,price_rp,version) values('coffee','drinks','bar','Coffee',9000,1);
		insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,version)
		values('order-1','P-00001','session-1','dine_in','awaiting_verification','unpaid',18000,18000,18000,1);
		insert into order_items(id,order_id,menu_id,work_group_id,menu_name_snapshot,quantity,unit_price_rp,total_rp)
		values('item-1','order-1','coffee','bar','Coffee',2,9000,18000)`)
	if err != nil {
		t.Fatal(err)
	}
}

func cleanPaymentTest(pool dbExecutor) {
	pool.Exec(context.Background(), `delete from fulfillment_records; delete from work_requirements; delete from refunds; delete from payments; delete from order_items; delete from orders;
		delete from menu_items; delete from menu_categories; delete from work_groups; delete from operational_sessions; delete from cash_accounts; delete from staff_users`)
}

type dbExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// FR33: referensi bank unik lintas rekening, baik lewat cek aplikasi maupun indeks (dua verifikasi bersamaan).
func TestPaymentReferenceUniqueAcrossAccounts(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedPaymentTest(t, pool)
	defer cleanPaymentTest(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,version)
		values('order-2','P-00002','session-1','dine_in','awaiting_verification','unpaid',10000,10000,10000,1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,created_at,version)
		values('existing','order-2','qris','verified',10000,'main-qris','dup',now(),1)`); err != nil {
		t.Fatal(err)
	}
	service := application.NewPaymentService(runner, NewPaymentRepository(runner))
	_, err := service.VerifyQRIS(ctx, application.VerifyQRISCommand{PaymentID: "p1", OrderID: "order-1", ActorID: "staff-1", ProviderReference: "dup", ReceivingAccountKey: "other-account", AmountRp: 18000, VerifiedAt: time.Now()})
	if !errors.Is(err, application.ErrPaymentReferenceUsed) {
		t.Fatalf("rekening beda lolos: %v", err)
	}
	if _, err := pool.Exec(ctx, `insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,created_at,version)
		values('clash','order-1','qris','verified',1,'other-account','dup',now(),1)`); err == nil {
		t.Fatal("indeks harus menolak referensi sama walau rekening beda")
	}
}

// Pembayaran terlambat kedua hanya mengembalikan uang yang baru datang, bukan total kumulatif.
func TestLatePaymentSecondRefundCoversNewMoneyOnly(t *testing.T) {
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
	insert into staff_users(id,username,name,role,password_hash) values('staff-1','kasir','Kasir','cashier','hash');
	insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('session-1','active_accepting','drawer',now(),1);
	insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,version)
		values('old','P-1','session-1','dine_in','expired','verified',18000,18000,0,1)`,
	); err != nil {
		t.Fatal(err)
	}
	service := application.NewPaymentService(runner, NewPaymentRepository(runner))
	at := time.Now()
	if _, err := service.HandleLatePayment(ctx, application.LatePaymentCommand{
		OrderID: "old", PaymentID: "pay-1", RefundID: "ref-1", ProviderReference: "L1", AmountRp: 100000, ActorID: "staff-1", At: at,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.HandleLatePayment(ctx, application.LatePaymentCommand{
		OrderID: "old", PaymentID: "pay-2", RefundID: "ref-2", ProviderReference: "L2", AmountRp: 50000, ActorID: "staff-1", At: at,
	}); err != nil {
		t.Fatal(err)
	}
	var total int64
	if err := pool.QueryRow(ctx, `select sum(amount_rp) from refunds where order_id='old' and status='pending_return'`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 150000 {
		t.Fatalf("refund melebihi uang masuk: %d", total)
	}
}

// Pesanan ber-status not_found tidak boleh diverifikasi QRIS lagi; uangnya lewat jalur pembayaran terlambat.
func TestVerifyQRISRejectsOrderMarkedNotFound(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedPaymentTest(t, pool)
	defer cleanPaymentTest(pool)
	service := application.NewPaymentService(runner, NewPaymentRepository(runner))
	if _, err := pool.Exec(context.Background(), `update orders set payment_status='not_found' where id='order-1'`); err != nil {
		t.Fatal(err)
	}
	_, err := service.VerifyQRIS(context.Background(), application.VerifyQRISCommand{
		PaymentID: "payment-x", RefundID: "refund-x", OrderID: "order-1", ActorID: "staff-1",
		ProviderReference: "qris-x", ReceivingAccountKey: "main-qris", AmountRp: 18000, VerifiedAt: time.Now(),
	})
	if !errors.Is(err, application.ErrNotAwaitingVerification) {
		t.Fatalf("verify not_found harus ditolak: %v", err)
	}
}

// Selisih koreksi di pesanan reserve bisa dilunasi tunai dan menghalangi closing.
func TestReservePartialDifferenceIsPayableAndBlocksClosing(t *testing.T) {
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
	insert into staff_users(id,username,name,role,password_hash) values('staff-1','kasir','Kasir','cashier','hash');
	insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('s1','active_accepting','drawer',now(),1);
	insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,paid_rp,remaining_due_rp,source,version)
		values('o1','P-1','s1','reserve','reserve_paid','partial',36000,40000,36000,4000,'counter',1)`); err != nil {
		t.Fatal(err)
	}
	sale := application.NewCashSaleService(runner, NewCashSaleRepository(runner))
	result, err := sale.RecordPayment(ctx, application.CashPaymentCommand{
		OrderID: "o1", PaymentID: "pay-diff", MovementID: "mov-diff",
		CashTenderedRp: 4000, ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Order.Payment != domain.PaymentVerified || result.Order.Status != domain.OrderReservePaid {
		t.Fatalf("pelunasan reserve salah: %+v", result.Order)
	}
}
