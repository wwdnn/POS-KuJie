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

// sessionFixture seeds only a drawer, not a shift: these tests are about
// opening one.
func sessionFixture(t *testing.T) (*application.OperationalSessionService, *pgxpool.Pool) {
	t.Helper()
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	if _, err := pool.Exec(context.Background(), `
		insert into staff_users(id,username,name,role,password_hash) values('staff-1','kasir','Kasir','cashier','hash');
		insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer')`); err != nil {
		t.Fatal(err)
	}
	return application.NewOperationalSessionService(runner, NewOperationalSessionRepository(runner)), pool
}

func sessionCount(t *testing.T, pool *pgxpool.Pool, sessionID, countID string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `insert into cash_counts(id,cash_account_id,operational_session_id,amount_rp,expected_amount_rp,difference_rp,count_type,actor_id,actor_role)
		values($1,'drawer',$2,200000,200000,0,'final','staff-1','cashier')`, countID, sessionID); err != nil {
		t.Fatal(err)
	}
}

func sampleOpen(sessionID string) application.OpenSessionCommand {
	return application.OpenSessionCommand{
		SessionID: sessionID, MovementID: "movement-" + sessionID, CashAccountID: "drawer",
		PhysicalAmountRp: 200000, ActorID: "staff-1", ActorRole: "cashier", At: time.Now(),
	}
}

func TestOpenSessionBooksOpeningFloatIntoDrawer(t *testing.T) {
	sessions, pool := sessionFixture(t)
	session, err := sessions.Open(context.Background(), sampleOpen("session-1"))
	if err != nil {
		t.Fatal(err)
	}
	if session.Status != domain.ActiveAccepting || session.Version != 1 {
		t.Fatalf("sesi tidak terbuka benar: %+v", session)
	}
	var amount int64
	if err := pool.QueryRow(context.Background(), `select amount_rp from cash_ledger_entries
		where operational_session_id='session-1' and kind='opening'`).Scan(&amount); err != nil {
		t.Fatal(err)
	}
	if amount != 200000 {
		t.Fatalf("modal awal tidak masuk laci: %d", amount)
	}
}

// Dua kasir membuka shift bersamaan: hanya satu boleh berhasil, kalau tidak
// laci shift kedua sudah berisi uang shift pertama dan semua hitungan meleset.
func TestOpenSessionAllowsOnlyOneConcurrentShift(t *testing.T) {
	sessions, pool := sessionFixture(t)
	var wait sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			_, results[i] = sessions.Open(context.Background(), sampleOpen([]string{"session-a", "session-b"}[i]))
		}(i)
	}
	wait.Wait()
	succeeded := 0
	for _, err := range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, application.ErrSessionAlreadyOpen):
		default:
			t.Fatalf("kegagalan tak terduga: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("shift terbuka ganda: %v", results)
	}
	var open int
	if err := pool.QueryRow(context.Background(), `select count(*) from operational_sessions where status <> 'closed'`).Scan(&open); err != nil {
		t.Fatal(err)
	}
	if open != 1 {
		t.Fatalf("jumlah shift aktif salah: %d", open)
	}
}

// Jawaban hilang di jalan lalu tablet mengirim ulang pembukaan yang sama:
// bukan kesalahan, dan modal tidak boleh masuk dua kali.
func TestOpenSessionResendIsIdempotent(t *testing.T) {
	sessions, pool := sessionFixture(t)
	ctx := context.Background()
	first, err := sessions.Open(ctx, sampleOpen("session-1"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := sessions.Open(ctx, sampleOpen("session-1"))
	if err != nil {
		t.Fatalf("kiriman ulang ditolak: %v", err)
	}
	if second.Version != first.Version {
		t.Fatalf("kiriman ulang mengubah sesi: %+v vs %+v", second, first)
	}
	var movements int
	if err := pool.QueryRow(ctx, `select count(*) from cash_ledger_entries where kind='opening'`).Scan(&movements); err != nil {
		t.Fatal(err)
	}
	if movements != 1 {
		t.Fatalf("modal awal masuk dua kali: %d", movements)
	}
}

func TestSessionGoesFromAcceptingToStoppedToClosed(t *testing.T) {
	sessions, pool := sessionFixture(t)
	ctx := context.Background()
	opened, err := sessions.Open(ctx, sampleOpen("session-1"))
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := sessions.StopAccepting(ctx, "session-1", opened.Version, time.Now())
	if err != nil || stopped.Status != domain.StoppedAccepting {
		t.Fatalf("berhenti menerima pesanan gagal: %+v %v", stopped, err)
	}
	sessionCount(t, pool, "session-1", "count-1")
	closed, err := sessions.Close(ctx, "session-1", stopped.Version, "count-1", time.Now())
	if err != nil || closed.Status != domain.Closed {
		t.Fatalf("tutup shift gagal: %+v %v", closed, err)
	}
	// Setelah tutup, shift baru boleh dibuka.
	if _, err := sessions.Open(ctx, sampleOpen("session-2")); err != nil {
		t.Fatalf("shift berikutnya tidak bisa dibuka: %v", err)
	}
}

// Versi basi berarti tablet bekerja dari gambaran lama; perubahannya ditolak.
func TestSessionRejectsStaleVersionAndSkippedStep(t *testing.T) {
	sessions, _ := sessionFixture(t)
	ctx := context.Background()
	opened, err := sessions.Open(ctx, sampleOpen("session-1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.StopAccepting(ctx, "session-1", opened.Version+5, time.Now()); !errors.Is(err, application.ErrInvalidSession) {
		t.Fatalf("versi basi diterima: %v", err)
	}
	// Menutup langsung tanpa berhenti menerima pesanan akan meninggalkan
	// pesanan yang sudah dibayar tanpa dapur yang masih bekerja.
	if _, err := sessions.Close(ctx, "session-1", opened.Version, "count-1", time.Now()); !errors.Is(err, application.ErrInvalidSession) {
		t.Fatalf("tutup langsung diterima: %v", err)
	}
}

func TestCurrentSessionReportsAbsenceDistinctly(t *testing.T) {
	sessions, _ := sessionFixture(t)
	if _, err := sessions.Current(context.Background()); !errors.Is(err, application.ErrNoOpenSession) {
		t.Fatalf("tidak ada shift harus punya error sendiri: %v", err)
	}
}

func TestCloseNeedsOwnFinalCountAndNoUnsettledOrders(t *testing.T) {
	sessions, pool := sessionFixture(t)
	ctx := context.Background()
	opened, _ := sessions.Open(ctx, sampleOpen("session-1"))
	stopped, err := sessions.StopAccepting(ctx, "session-1", opened.Version, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.Close(ctx, "session-1", stopped.Version, "", time.Now()); !errors.Is(err, application.ErrFinalCountRequired) {
		t.Fatalf("close without count: %v", err)
	}
	if _, err := sessions.Close(ctx, "session-1", stopped.Version, "nope", time.Now()); !errors.Is(err, application.ErrFinalCountRequired) {
		t.Fatalf("close with unknown count: %v", err)
	}
	// A count that belongs to another session or account must not close this one.
	if _, err := pool.Exec(ctx, `insert into cash_accounts(id,name,kind) values('safe','Safe','cafe');
		insert into cash_counts(id,cash_account_id,operational_session_id,amount_rp,expected_amount_rp,difference_rp,count_type,actor_id,actor_role)
		values('safe-count','safe','session-1',0,0,0,'final','staff-1','cashier')`); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.Close(ctx, "session-1", stopped.Version, "safe-count", time.Now()); !errors.Is(err, application.ErrFinalCountRequired) {
		t.Fatalf("close with other account count: %v", err)
	}
	if _, err := pool.Exec(ctx, `insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,remaining_due_rp,source,version)
		values('o-open','P-1','session-1','dine_in','awaiting_payment','unpaid',1000,1000,1000,'counter',1)`); err != nil {
		t.Fatal(err)
	}
	sessionCount(t, pool, "session-1", "count-1")
	if _, err := sessions.Close(ctx, "session-1", stopped.Version, "count-1", time.Now()); !errors.Is(err, application.ErrClosingBlocked) {
		t.Fatalf("close with unsettled order: %v", err)
	}
	// Order yang lewat batas bayar bukan lagi pekerjaan terbuka (FR30/FR73).
	if _, err := pool.Exec(ctx, `update orders set checkout_deadline_at=now()-interval '1 minute' where id='o-open'`); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.Close(ctx, "session-1", stopped.Version, "count-1", time.Now()); errors.Is(err, application.ErrClosingBlocked) {
		t.Fatalf("order lewat batas masih menahan closing: %v", err)
	}
}

// Sesi tidak boleh ditutup selagi ada pesanan antre yang masih punya selisih koreksi (FR52).
func TestClosingBlocksQueuedOrderWithUnpaidDifference(t *testing.T) {
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
	insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('s1','active_accepting','drawer',now(),1);
		insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,paid_rp,remaining_due_rp,version)
		values('o1','P-1','s1','dine_in','queued','partial',36000,40000,36000,4000,1)`); err != nil {
		t.Fatal(err)
	}
	repo := NewOperationalSessionRepository(runner)
	var n int
	if err := runner.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		n, err = repo.UnsettledCount(ctx, "s1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("selisih koreksi lolos dari closing: %d", n)
	}
}

// Reserve dengan selisih belum lunas juga menahan closing.
func TestClosingBlocksReserveWithUnpaidDifference(t *testing.T) {
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
	insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('s1','active_accepting','drawer',now(),1);
	insert into orders(id,code,operational_session_id,service_type,order_status,payment_status,subtotal_rp,total_rp,paid_rp,remaining_due_rp,version)
		values('o1','P-1','s1','reserve','reserve_paid','partial',36000,40000,36000,4000,1)`); err != nil {
		t.Fatal(err)
	}
	repo := NewOperationalSessionRepository(runner)
	var n int
	if err := runner.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		n, err = repo.UnsettledCount(ctx, "s1")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("reserve dengan selisih lolos dari closing: %d", n)
	}
}
