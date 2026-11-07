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

func dispatchFixture(t *testing.T) (*application.DispatchService, *application.CashSaleService, *pgxpool.Pool) {
	t.Helper()
	sale, _, pool := cashSaleFixture(t)
	runner, _ := openTransactionTest(t)
	return application.NewDispatchService(runner, NewDispatchRepository(runner)), sale, pool
}

func sampleDispatch(id string) application.DispatchCommand {
	return application.DispatchCommand{
		DispatchID: id, OrderID: "order-1", GroupID: "bar", Method: "manual",
		ActorID: "staff-1", At: time.Now(),
	}
}

func TestDispatchRecordsHandoverForQueuedOrder(t *testing.T) {
	dispatches, sale, _ := dispatchFixture(t)
	if _, err := sale.RecordSale(context.Background(), sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := dispatches.Record(ctx, sampleDispatch("dispatch-1")); err != nil {
		t.Fatal(err)
	}
	listed, err := dispatches.ForOrder(ctx, "order-1")
	if err != nil || len(listed) != 1 {
		t.Fatalf("penyerahan tiket tidak tercatat: %+v %v", listed, err)
	}
	if listed[0].Method != "manual" || listed[0].GroupID != "bar" || listed[0].ActorID != "staff-1" {
		t.Fatalf("jejak penyerahan salah: %+v", listed[0])
	}
}

// Cetak ulang karena kertas habis adalah peristiwa nyata dan harus tercatat
// dua kali, bukan dibuang diam-diam.
func TestDispatchKeepsEveryReprint(t *testing.T) {
	dispatches, sale, _ := dispatchFixture(t)
	if _, err := sale.RecordSale(context.Background(), sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first := sampleDispatch("dispatch-1")
	first.Method = "printed"
	if _, err := dispatches.Record(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := sampleDispatch("dispatch-2")
	second.Method = "printed"
	if _, err := dispatches.Record(ctx, second); err != nil {
		t.Fatal(err)
	}
	listed, err := dispatches.ForOrder(ctx, "order-1")
	if err != nil || len(listed) != 2 {
		t.Fatalf("cetak ulang hilang: %+v %v", listed, err)
	}
}

func TestDispatchRejectsUnknownGroupMethodAndOrder(t *testing.T) {
	dispatches, sale, _ := dispatchFixture(t)
	if _, err := sale.RecordSale(context.Background(), sampleCashSale("order-1")); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	wrongGroup := sampleDispatch("dispatch-1")
	wrongGroup.GroupID = "dapur"
	if _, err := dispatches.Record(ctx, wrongGroup); !errors.Is(err, application.ErrInvalidDispatch) {
		t.Fatalf("grup yang tidak punya pekerjaan tidak ditolak: %v", err)
	}
	wrongMethod := sampleDispatch("dispatch-2")
	wrongMethod.Method = "telepati"
	if _, err := dispatches.Record(ctx, wrongMethod); !errors.Is(err, application.ErrInvalidDispatch) {
		t.Fatalf("cara penyerahan asing tidak ditolak: %v", err)
	}
	missing := sampleDispatch("dispatch-3")
	missing.OrderID = "tidak-ada"
	if _, err := dispatches.Record(ctx, missing); !errors.Is(err, application.ErrOrderNotFound) {
		t.Fatalf("pesanan tidak ada tidak ditolak: %v", err)
	}
}

// Pesanan yang belum dibayar tidak boleh dikirim ke dapur.
func TestDispatchRefusesOrderThatIsNotQueued(t *testing.T) {
	dispatches, _, pool := dispatchFixture(t)
	_, err := pool.Exec(context.Background(), `
		insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,
			subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,version)
			values('order-9','P-20001','session-1','dine_in','awaiting_payment','unpaid',18000,0,18000,0,18000,1);
		insert into work_requirements(id,order_id,work_group_id,status,required_quantity,version)
			values('req-9','order-9','bar','pending',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	command := sampleDispatch("dispatch-1")
	command.OrderID = "order-9"
	if _, err := dispatches.Record(context.Background(), command); !errors.Is(err, application.ErrNotQueued) {
		t.Fatalf("pesanan belum dibayar ikut dikirim ke dapur: %v", err)
	}
}

// Catatan darurat dikirim ulang dari HP yang sempat offline: isinya harus
// tetap satu, bukan dua pesanan kembar di mata dapur.
func TestEmergencyNoteIsIdempotentOnResend(t *testing.T) {
	dispatches, _, pool := dispatchFixture(t)
	note := domain.EmergencyNote{
		ID: "note-1", OrderCode: "P-00007", Items: "2 kopi susu", CreatedBy: "staff-1",
		SessionID: "session-1", CreatedAt: time.Now(),
	}
	ctx := context.Background()
	first, err := dispatches.AddNote(ctx, note)
	if err != nil {
		t.Fatal(err)
	}
	note.Items = "berubah di HP"
	second, err := dispatches.AddNote(ctx, note)
	if err != nil {
		t.Fatal(err)
	}
	if second.Items != first.Items {
		t.Fatalf("kiriman ulang menimpa catatan: %q vs %q", second.Items, first.Items)
	}
	var count int
	if err := pool.QueryRow(ctx, `select count(*) from emergency_notes`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("catatan darurat kembar: %d", count)
	}
}

func TestEmergencyNoteRejectsEmptyContent(t *testing.T) {
	dispatches, _, _ := dispatchFixture(t)
	if _, err := dispatches.AddNote(context.Background(), domain.EmergencyNote{ID: "note-1", OrderCode: "P-1", CreatedBy: "staff-1"}); !errors.Is(err, application.ErrInvalidNote) {
		t.Fatalf("catatan kosong diterima: %v", err)
	}
}
