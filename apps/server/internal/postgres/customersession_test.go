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

func customerSessionFixture(t *testing.T) (*application.CustomerSessionService, *pgxpool.Pool) {
	t.Helper()
	_, _, pool := cashSaleFixture(t)
	runner, _ := openTransactionTest(t)
	return application.NewCustomerSessionService(runner, NewCustomerSessionRepository(runner)), pool
}

func newSessionCommand(id string) application.NewCustomerSession {
	return application.NewCustomerSession{
		SessionID: id, TableID: "table-1", Token: "token-" + id, At: time.Now(),
	}
}

// Token sesi tidak boleh tersimpan apa adanya: salinan basis data tidak boleh
// langsung memberi orang sesi yang hidup.
func TestCustomerSessionStoresOnlyTheTokenFingerprint(t *testing.T) {
	sessions, pool := customerSessionFixture(t)
	ctx := context.Background()
	if _, err := sessions.Create(ctx, newSessionCommand("cust-1")); err != nil {
		t.Fatal(err)
	}
	var stored []byte
	if err := pool.QueryRow(ctx, `select token_hash from customer_sessions where id='cust-1'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) == "token-cust-1" {
		t.Fatal("token tersimpan apa adanya")
	}
	found, err := sessions.ByToken(ctx, "token-cust-1", time.Now())
	if err != nil || found.ID != "cust-1" || found.TableID != "table-1" {
		t.Fatalf("sesi tidak ditemukan lewat token: %+v %v", found, err)
	}
	if _, err := sessions.ByToken(ctx, "token-salah", time.Now()); !errors.Is(err, application.ErrSessionNotFound) {
		t.Fatalf("token salah diterima: %v", err)
	}
}

// HP yang tertinggal tidak boleh memesan di meja tamu berikutnya.
func TestCustomerSessionStopsWorkingAfterItsWindow(t *testing.T) {
	sessions, _ := customerSessionFixture(t)
	ctx := context.Background()
	if _, err := sessions.Create(ctx, newSessionCommand("cust-1")); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(application.CustomerSessionDuration + time.Minute)
	if _, err := sessions.ByID(ctx, "cust-1", later); !errors.Is(err, application.ErrSessionNotFound) {
		t.Fatalf("sesi kedaluwarsa masih hidup: %v", err)
	}
	if _, err := sessions.ByToken(ctx, "token-cust-1", later); !errors.Is(err, application.ErrSessionNotFound) {
		t.Fatalf("token kedaluwarsa masih hidup: %v", err)
	}
}

func TestCustomerSessionRefusesUnknownTable(t *testing.T) {
	sessions, _ := customerSessionFixture(t)
	command := newSessionCommand("cust-1")
	command.TableID = "meja-hantu"
	if _, err := sessions.Create(context.Background(), command); !errors.Is(err, application.ErrTableNotFound) {
		t.Fatalf("meja tidak dikenal diterima: %v", err)
	}
}

func seedAwaitingPayment(t *testing.T, pool *pgxpool.Pool, orderID string, deadline time.Time) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `
		insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,
			subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,checkout_deadline_at,version)
		values($1,'P-40001','session-1','dine_in','awaiting_payment','unpaid',18000,0,18000,0,18000,$2,1)`, orderID, deadline); err != nil {
		t.Fatal(err)
	}
}

// Tamu menekan "sudah bayar": pesanan masuk antrean pemeriksaan, belum lunas.
func TestClaimPaidOnlyMovesOrderIntoReview(t *testing.T) {
	sessions, pool := customerSessionFixture(t)
	ctx := context.Background()
	seedAwaitingPayment(t, pool, "order-7", time.Now().Add(time.Hour))
	order, err := sessions.ClaimPaid(ctx, "order-7", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if order.Status != domain.OrderAwaitingVerification || order.Payment == domain.PaymentVerified {
		t.Fatalf("klaim tamu langsung melunasi pesanan: %+v", order)
	}
	// Tekan dua kali bukan kesalahan.
	again, err := sessions.ClaimPaid(ctx, "order-7", time.Now())
	if err != nil || again.Version != order.Version {
		t.Fatalf("tekan dua kali mengubah pesanan: %+v %v", again, err)
	}
}

// Lewat batas waktu, jumlah QRIS yang dilihat tamu bukan lagi yang akan
// dilihat kasir, jadi klaimnya kedaluwarsa.
func TestClaimPaidExpiresPastTheCheckoutDeadline(t *testing.T) {
	sessions, pool := customerSessionFixture(t)
	ctx := context.Background()
	seedAwaitingPayment(t, pool, "order-7", time.Now().Add(-time.Minute))
	if _, err := sessions.ClaimPaid(ctx, "order-7", time.Now()); !errors.Is(err, application.ErrCheckoutExpired) {
		t.Fatalf("klaim lewat batas waktu diterima: %v", err)
	}
	var status string
	if err := pool.QueryRow(ctx, `select order_status from orders where id='order-7'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "expired" {
		t.Fatalf("pesanan tidak ditandai kedaluwarsa: %s", status)
	}
}

func TestClaimPaidRefusesOrderThatIsNotAwaitingPayment(t *testing.T) {
	sessions, pool := customerSessionFixture(t)
	seedAwaitingVerification(t, pool, "order-8", "P-40002")
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `update orders set order_status='cancelled' where id='order-8'`); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.ClaimPaid(ctx, "order-8", time.Now()); !errors.Is(err, application.ErrNotAwaitingClaim) {
		t.Fatalf("pesanan batal ikut diklaim: %v", err)
	}
	if _, err := sessions.ClaimPaid(ctx, "tidak-ada", time.Now()); !errors.Is(err, application.ErrOrderNotFound) {
		t.Fatalf("pesanan tidak ada tidak ditolak jelas: %v", err)
	}
}
