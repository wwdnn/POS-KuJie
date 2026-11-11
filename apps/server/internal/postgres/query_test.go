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

func queryFixtureWithPool(t *testing.T) (*application.QueryService, *application.CashSaleService, *pgxpool.Pool) {
	t.Helper()
	sale, _, pool := cashSaleFixture(t)
	runner, _ := openTransactionTest(t)
	return application.NewQueryService(runner, NewQueryRepository(runner)), sale, pool
}

func TestQueryReadsBackEverythingACashSaleWrote(t *testing.T) {
	queries, sale, _ := queryFixtureWithPool(t)
	result, err := sale.RecordSale(context.Background(), sampleCashSale("order-1"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	order, err := queries.Order(ctx, "order-1", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if order.Code != result.Order.Code || order.QueueNumber != 1 || order.TotalRp != 36000 {
		t.Fatalf("pesanan terbaca beda dari yang ditulis: %+v", order)
	}
	if len(order.Items) != 1 || order.Items[0].Quantity != 2 || order.Items[0].Name == "" {
		t.Fatalf("item pesanan tidak lengkap: %+v", order.Items)
	}
	if order.Source != "counter" {
		t.Fatalf("sumber pesanan hilang: %q", order.Source)
	}

	byCode, err := queries.OrderByCode(ctx, order.Code)
	if err != nil || byCode.ID != "order-1" {
		t.Fatalf("pencarian lewat kode gagal: %+v %v", byCode, err)
	}

	queued, err := queries.OrdersByStatus(ctx, domain.OrderQueued)
	if err != nil || len(queued) != 1 || queued[0].ID != "order-1" {
		t.Fatalf("daftar antrean salah: %d %v", len(queued), err)
	}

	progress, err := queries.Progress(ctx, "order-1")
	if err != nil || len(progress) != 1 {
		t.Fatalf("progres kerja kosong: %+v %v", progress, err)
	}
	if progress[0].GroupID != "bar" || progress[0].ProducedQty != 0 || progress[0].DeliveredQty != 0 {
		t.Fatalf("progres awal tidak nol: %+v", progress[0])
	}

	payments, refunds, err := queries.SessionMoney(ctx, "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(payments) != 1 || payments[0].Method != "cash" || payments[0].AmountRp != 36000 {
		t.Fatalf("pembayaran sesi salah: %+v", payments)
	}
	if payments[0].CashTenderedRp != 50000 || payments[0].CashChangeRp != 14000 {
		t.Fatalf("uang diserahkan/kembalian tidak terbaca: %+v", payments[0])
	}
	if len(refunds) != 0 {
		t.Fatalf("refund muncul tanpa sebab: %+v", refunds)
	}
}

// Jendela akses ada supaya tamu berikutnya yang memindai meja sama tidak bisa
// membaca struk tamu sebelumnya.
func TestQueryHidesOrderAfterAccessWindowCloses(t *testing.T) {
	queries, sale, _ := queryFixtureWithPool(t)
	sold, err := sale.RecordSale(context.Background(), sampleCashSale("order-1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := queries.Order(context.Background(), "order-1", time.Now().Add(application.AccessDuration+time.Minute)); !errors.Is(err, application.ErrAccessExpired) {
		t.Fatalf("pesanan kedaluwarsa masih terbaca: %v", err)
	}
	// Kasir yang mencari lewat kode tercetak tidak terikat jendela itu.
	if _, err := queries.OrderByCode(context.Background(), sold.Order.Code); err != nil {
		t.Fatalf("kasir kehilangan akses lewat kode: %v", err)
	}
}

func TestQueryReportsMissingOrderDistinctly(t *testing.T) {
	queries, _, _ := queryFixtureWithPool(t)
	if _, err := queries.Order(context.Background(), "tidak-ada", time.Now()); !errors.Is(err, application.ErrOrderNotFound) {
		t.Fatalf("pesanan tidak ada harus punya error sendiri: %v", err)
	}
	if _, err := queries.OrderByCode(context.Background(), "P-99999"); !errors.Is(err, application.ErrOrderNotFound) {
		t.Fatalf("kode tidak ada harus punya error sendiri: %v", err)
	}
}

// Dua pesanan di sesi pelanggan yang sama harus terbaca dua-duanya, dan
// pesanan milik sesi lain tidak boleh ikut bocor.
func TestQuerySeparatesOrdersPerCustomerSession(t *testing.T) {
	queries, _, pool := queryFixtureWithPool(t)
	_, err := pool.Exec(context.Background(), `
		insert into customer_sessions(id,table_id,token_hash,created_at,expires_at) values
			('cs-1','table-1',decode('aa','hex'),now(),now()+interval '5 hours'),
			('cs-2','table-1',decode('bb','hex'),now(),now()+interval '5 hours');
		insert into orders(id,code,operational_session_id,customer_session_id,service_type,order_status,payment_status,
			subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,version) values
			('o-a','P-10001','session-1','cs-1','dine_in','awaiting_payment','unpaid',18000,0,18000,0,18000,1),
			('o-b','P-10002','session-1','cs-1','dine_in','awaiting_payment','unpaid',18000,0,18000,0,18000,1),
			('o-c','P-10003','session-1','cs-2','dine_in','awaiting_payment','unpaid',18000,0,18000,0,18000,1)`)
	if err != nil {
		t.Fatal(err)
	}
	mine, _, err := queries.CustomerOrders(context.Background(), "cs-1", nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 2 || mine[0].ID != "o-a" || mine[1].ID != "o-b" {
		t.Fatalf("pesanan sesi pelanggan salah: %+v", mine)
	}
}

// Laporan tutup kas membaca pembayaran dan refund dalam satu transaksi supaya
// uang masuk dan uang keluar tidak pernah terlihat dari dua titik waktu beda.
func TestQueryPairsSessionPaymentsWithRefunds(t *testing.T) {
	queries, sale, pool := queryFixtureWithPool(t)
	if _, err := sale.RecordSale(context.Background(), sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	_, err := pool.Exec(context.Background(), `
		insert into refunds(id,order_id,source_payment_id,status,reason,amount_rp,created_by,version)
			values('refund-1','order-1','payment-order-1','pending_return','kelebihan bayar',5000,'staff-1',1);
		insert into refund_disbursements(id,refund_id,method,amount_rp,actor_id,actor_role,reference,created_at)
			values('disb-1','refund-1','cash',5000,'staff-1','cashier','tunai',now())`)
	if err != nil {
		t.Fatal(err)
	}
	payments, refunds, err := queries.SessionMoney(context.Background(), "session-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(payments) != 1 || len(refunds) != 1 {
		t.Fatalf("pasangan uang masuk/keluar salah: %d %d", len(payments), len(refunds))
	}
	if !refunds[0].MarkedDone || refunds[0].DoneMethod != "cash" || refunds[0].DoneBy != "staff-1" {
		t.Fatalf("jejak pembayaran refund hilang: %+v", refunds[0])
	}
	perOrder, err := queries.RefundsForOrder(context.Background(), "order-1")
	if err != nil || len(perOrder) != 1 || perOrder[0].ID != "refund-1" {
		t.Fatalf("refund per pesanan salah: %+v %v", perOrder, err)
	}
}

// Refund yang belum dibayarkan tidak boleh terlihat seolah sudah selesai.
func TestQueryKeepsUnpaidRefundOpen(t *testing.T) {
	queries, sale, pool := queryFixtureWithPool(t)
	if _, err := sale.RecordSale(context.Background(), sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `insert into refunds(id,order_id,status,reason,amount_rp,created_by,version)
		values('refund-1','order-1','pending_return','kelebihan bayar',5000,'staff-1',1)`); err != nil {
		t.Fatal(err)
	}
	refunds, err := queries.RefundsForOrder(context.Background(), "order-1")
	if err != nil || len(refunds) != 1 {
		t.Fatalf("refund tidak terbaca: %+v %v", refunds, err)
	}
	if refunds[0].MarkedDone || !refunds[0].DoneAt.IsZero() {
		t.Fatalf("refund belum dibayar terlihat selesai: %+v", refunds[0])
	}
}

// Baca order harus memuat opsi tiap baris. Tanpa itu pelanggan kehilangan opsi
// di rincian dan "Pesan ulang" mengirim option_ids kosong untuk menu beropsi wajib.
func TestQueryLoadsItemOptions(t *testing.T) {
	queries, sale, pool := queryFixtureWithPool(t)
	ctx := context.Background()
	if _, err := sale.RecordSale(ctx, sampleCashSale("order-opt")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `insert into order_item_options(order_item_id,option_id,group_name_snapshot,option_name_snapshot,price_delta_rp)
		select id,null,'Gula','Less',0 from order_items where order_id='order-opt'`); err != nil {
		t.Fatal(err)
	}
	order, err := queries.Order(ctx, "order-opt", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(order.Items[0].Options) != 1 || order.Items[0].Options[0].Name != "Less" || order.Items[0].Options[0].GroupName != "Gula" {
		t.Fatalf("opsi tidak terbaca: %+v", order.Items[0].Options)
	}
}

func TestQueryLoadsCancelReason(t *testing.T) {
	queries, sale, pool := queryFixtureWithPool(t)
	ctx := context.Background()
	if _, err := sale.RecordSale(ctx, sampleCashSale("order-cancel")); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `update orders set order_status='cancelled', cancel_reason='Menu habis' where id='order-cancel'`); err != nil {
		t.Fatal(err)
	}
	order, err := queries.Order(ctx, "order-cancel", time.Now())
	if err != nil || order.CancelReason != "Menu habis" {
		t.Fatalf("cancel_reason=%q err=%v", order.CancelReason, err)
	}
}
