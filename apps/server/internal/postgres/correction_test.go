package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func correctionFixture(t *testing.T) (*application.CorrectionService, *application.CashSaleService, *pgxpool.Pool) {
	t.Helper()
	sale, _, pool := cashSaleFixture(t)
	runner, _ := openTransactionTest(t)
	return application.NewCorrectionService(runner, NewCorrectionRepository(runner)), sale, pool
}

// Pesanan meja yang menunggu diperiksa kasir.
func seedAwaitingVerification(t *testing.T, pool *pgxpool.Pool, orderID, code string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,
			subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,version)
		values($1,$2,'session-1','dine_in','awaiting_verification','unpaid',18000,0,18000,0,18000,1)`, orderID, code); err != nil {
		t.Fatal(err)
	}
}

// Tamu bilang sudah bayar tapi transfernya tidak kelihatan. Pesanan tidak
// langsung dibatalkan karena uangnya mungkin masih dalam perjalanan.
func TestMarkPaymentNotFoundKeepsOrderAliveWithAccessWindow(t *testing.T) {
	corrections, _, pool := correctionFixture(t)
	seedAwaitingVerification(t, pool, "order-5", "P-30001")
	order, err := corrections.MarkPaymentNotFound(context.Background(), "order-5", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if order.Payment != domain.PaymentNotFound || order.Status == domain.OrderCancelled {
		t.Fatalf("pesanan salah ditandai: %+v", order)
	}
	if order.AccessUntil.Before(time.Now()) {
		t.Fatalf("tamu kehilangan akses untuk menunjukkan bukti: %v", order.AccessUntil)
	}
	if order.Version != 2 {
		t.Fatalf("versi tidak naik: %d", order.Version)
	}
}

func TestMarkPaymentNotFoundRefusesOrderNotUnderReview(t *testing.T) {
	corrections, sale, _ := correctionFixture(t)
	if _, err := sale.RecordSale(context.Background(), sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := corrections.MarkPaymentNotFound(context.Background(), "order-1", time.Now()); !errors.Is(err, application.ErrNotAwaitingVerification) {
		t.Fatalf("pesanan lunas ikut ditandai hilang: %v", err)
	}
}

// Membatalkan hanya boleh setelah pembayaran diperiksa dan dinyatakan hilang.
func TestCancelRequiresPaymentMarkedNotFoundAndAReason(t *testing.T) {
	corrections, _, pool := correctionFixture(t)
	seedAwaitingVerification(t, pool, "order-5", "P-30001")
	ctx := context.Background()

	if _, err := corrections.Cancel(ctx, "order-5", "tamu pergi", time.Now()); !errors.Is(err, application.ErrNotMarkedNotFound) {
		t.Fatalf("pembatalan tanpa pemeriksaan diterima: %v", err)
	}
	if _, err := corrections.MarkPaymentNotFound(ctx, "order-5", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := corrections.Cancel(ctx, "order-5", "", time.Now()); !errors.Is(err, application.ErrInvalidCorrection) {
		t.Fatalf("pembatalan tanpa alasan diterima: %v", err)
	}
	cancelled, err := corrections.Cancel(ctx, "order-5", "tamu pergi", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != domain.OrderCancelled || cancelled.CancelReason != "tamu pergi" {
		t.Fatalf("pembatalan tidak tersimpan: %+v", cancelled)
	}
	var reason string
	if err := pool.QueryRow(ctx, `select cancel_reason from orders where id='order-5'`).Scan(&reason); err != nil {
		t.Fatal(err)
	}
	if reason != "tamu pergi" {
		t.Fatalf("alasan pembatalan tidak tersimpan: %q", reason)
	}
}

// Penggantian yang lebih murah berutang selisih ke tamu, jadi pengembaliannya
// lahir bersama koreksinya dalam satu simpanan.
func TestCheaperReplacementCreatesTheRefundItOwes(t *testing.T) {
	corrections, sale, pool := correctionFixture(t)
	ctx := context.Background()
	if _, err := sale.RecordSale(ctx, sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	result, err := corrections.Add(ctx, application.CorrectionCommand{
		CorrectionID: "corr-1", RefundID: "refund-1", OrderID: "order-1", ActorID: "staff-1",
		Kind: "item_replacement_cheaper", Reason: "stok habis", AmountRp: 3000, At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.AmountRp != 3000 {
		t.Fatalf("selisih tidak tercatat: %+v", result)
	}
	var amount int64
	var status string
	if err := pool.QueryRow(ctx, `select amount_rp,status from refunds where id='refund-1'`).Scan(&amount, &status); err != nil {
		t.Fatal(err)
	}
	if amount != 3000 || status != "pending_return" {
		t.Fatalf("pengembalian selisih salah: %d %s", amount, status)
	}
	listed, err := corrections.ForOrder(ctx, "order-1")
	if err != nil || len(listed) != 1 {
		t.Fatalf("koreksi tidak terbaca: %+v %v", listed, err)
	}
}

func TestCorrectionRejectsBadShapesAndUnpaidOrders(t *testing.T) {
	corrections, sale, pool := correctionFixture(t)
	ctx := context.Background()
	if _, err := sale.RecordSale(ctx, sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	base := application.CorrectionCommand{
		CorrectionID: "corr-1", OrderID: "order-1", ActorID: "staff-1",
		Kind: "note", Reason: "catatan", At: time.Now(),
	}

	// Catatan biasa tidak boleh membawa uang.
	withMoney := base
	withMoney.AmountRp = 5000
	if _, err := corrections.Add(ctx, withMoney); !errors.Is(err, application.ErrInvalidCorrection) {
		t.Fatalf("catatan berisi uang diterima: %v", err)
	}
	// Penggantian lebih murah tanpa pengembalian berarti selisihnya raib.
	noRefund := base
	noRefund.Kind = "item_replacement_cheaper"
	noRefund.AmountRp = 3000
	if _, err := corrections.Add(ctx, noRefund); !errors.Is(err, application.ErrInvalidCorrection) {
		t.Fatalf("selisih tanpa pengembalian diterima: %v", err)
	}
	unknown := base
	unknown.Kind = "apa-saja"
	if _, err := corrections.Add(ctx, unknown); !errors.Is(err, application.ErrInvalidCorrection) {
		t.Fatalf("jenis koreksi asing diterima: %v", err)
	}
	// Pesanan yang belum dibayar belum punya apa pun untuk dikoreksi.
	seedAwaitingVerification(t, pool, "order-5", "P-30001")
	unpaid := base
	unpaid.OrderID = "order-5"
	if _, err := corrections.Add(ctx, unpaid); !errors.Is(err, application.ErrOrderNotPaid) {
		t.Fatalf("koreksi pada pesanan belum dibayar diterima: %v", err)
	}
}

// FR52: pengganti lebih mahal. Selisih jadi tagihan di pesanan yang sama,
// nomor antrean tetap, dan pesanan baru selesai setelah selisih lunas.
func TestPricierReplacementBillsDifferenceOnSameOrder(t *testing.T) {
	corrections, sale, pool := correctionFixture(t)
	ctx := context.Background()
	first, err := sale.RecordSale(ctx, sampleCashSale("order-1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := corrections.Add(ctx, application.CorrectionCommand{
		CorrectionID: "corr-up", OrderID: "order-1", ActorID: "staff-1",
		Kind: "item_replacement_pricier", Reason: "tukar ke menu lebih mahal", AmountRp: 4000, At: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	var status, payment string
	var total, due, queue int64
	read := func() {
		if err := pool.QueryRow(ctx, `select order_status,payment_status,total_rp,remaining_due_rp,queue_number from orders where id='order-1'`).Scan(&status, &payment, &total, &due, &queue); err != nil {
			t.Fatal(err)
		}
	}
	read()
	if status != "queued" || payment != "partial" || total != 40000 || due != 4000 || queue != first.Order.QueueNumber {
		t.Fatalf("tagihan selisih salah: %s %s %d %d %d", status, payment, total, due, queue)
	}
	// Dapur selesai lebih dulu, tapi pesanan belum boleh selesai selagi selisih belum lunas.
	if _, err := pool.Exec(ctx, `update work_requirements set completed_quantity=required_quantity, delivered_quantity=required_quantity where order_id='order-1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := sale.RecordPayment(ctx, application.CashPaymentCommand{
		OrderID: "order-1", PaymentID: "payment-diff", MovementID: "movement-diff",
		CashTenderedRp: 4000, ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	read()
	if status != "completed" || payment != "verified" || due != 0 || queue != first.Order.QueueNumber {
		t.Fatalf("setelah lunas: %s %s %d %d", status, payment, due, queue)
	}
}

func TestPricierReplacementRejectsUnpaidOrder(t *testing.T) {
	corrections, _, pool := correctionFixture(t)
	seedAwaitingVerification(t, pool, "order-9", "P-30009")
	_, err := corrections.Add(context.Background(), application.CorrectionCommand{
		CorrectionID: "corr-x", OrderID: "order-9", ActorID: "staff-1",
		Kind: "item_replacement_pricier", Reason: "x", AmountRp: 4000, At: time.Now(),
	})
	if err == nil {
		t.Fatal("pesanan belum lunas tidak boleh dikoreksi lebih mahal")
	}
}

// FR35/FR69: uang pembayaran terlambat/ganda dipakai membeli pesanan baru.
// Kurang -> sisa dibayar dulu; lebih -> sisa tetap refund; pesanan lama tidak berubah.
func TestAllocateRefundSpendsLatePaymentOnNewOrder(t *testing.T) {
	_, _, pool := correctionFixture(t)
	ctx := context.Background()
	runner, _ := openTransactionTest(t)
	service := application.NewPaymentService(runner, NewPaymentRepository(runner))
	exec := func(q string) {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,paid_rp,remaining_due_rp,version)
		values('old','P-1','session-1','dine_in','expired','verified',18000,18000,18000,0,1);
	insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,created_at,version)
		values('pay-old','old','qris','verified',18000,'main','ref-old',now(),1);
	insert into refunds(id,order_id,source_payment_id,status,reason,amount_rp,created_by,created_at,version)
		values('ref-1','old','pay-old','pending_return','terlambat',18000,'staff-1',now(),1);
	insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,source,version)
		values('new','P-2','session-1','dine_in','awaiting_payment','unpaid',14000,14000,14000,'counter',1);
	insert into order_items(id,order_id,menu_id,menu_name_snapshot,quantity,unit_price_rp,total_rp,work_group_id) values('it-new','new','menu-1','Kopi',1,14000,14000,'bar')`)
	result, err := service.AllocateRefund(ctx, application.AllocateRefundCommand{
		RefundID: "ref-1", OrderID: "new", PaymentID: "pay-new", RestRefundID: "ref-rest", ActorID: "staff-1", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Order.Status != domain.OrderQueued || result.Order.QueueNumber == 0 {
		t.Fatalf("pesanan baru belum masuk antrean: %+v", result.Order)
	}
	var allocated, rest int64
	var st string
	if err := pool.QueryRow(ctx, `select amount_rp,status from refunds where id='ref-1'`).Scan(&allocated, &st); err != nil || allocated != 14000 || st != "allocated" {
		t.Fatalf("refund terpakai salah: %d %s %v", allocated, st, err)
	}
	if err := pool.QueryRow(ctx, `select amount_rp from refunds where id='ref-rest' and status='pending_return'`).Scan(&rest); err != nil || rest != 4000 {
		t.Fatalf("sisa refund salah: %d %v", rest, err)
	}
	var oldStatus string
	_ = pool.QueryRow(ctx, `select order_status from orders where id='old'`).Scan(&oldStatus)
	if oldStatus != "expired" {
		t.Fatalf("pesanan lama berubah: %s", oldStatus)
	}
	var reqs int
	_ = pool.QueryRow(ctx, `select count(*) from work_requirements where order_id='new'`).Scan(&reqs)
	if reqs != 1 {
		t.Fatalf("dapur tidak menerima pesanan baru: %d", reqs)
	}
	// Refund yang sudah terpakai tidak bisa dipakai lagi.
	if _, err := service.AllocateRefund(ctx, application.AllocateRefundCommand{RefundID: "ref-1", OrderID: "new", PaymentID: "p3", RestRefundID: "r3", ActorID: "staff-1", At: time.Now()}); err == nil {
		t.Fatal("refund terpakai tidak boleh dialokasikan lagi")
	}
}
