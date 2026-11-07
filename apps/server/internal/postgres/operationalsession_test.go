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
	sessions, _ := sessionFixture(t)
	ctx := context.Background()
	opened, err := sessions.Open(ctx, sampleOpen("session-1"))
	if err != nil {
		t.Fatal(err)
	}
	stopped, err := sessions.StopAccepting(ctx, "session-1", opened.Version, time.Now())
	if err != nil || stopped.Status != domain.StoppedAccepting {
		t.Fatalf("berhenti menerima pesanan gagal: %+v %v", stopped, err)
	}
	closed, err := sessions.Close(ctx, "session-1", stopped.Version, time.Now())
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
	if _, err := sessions.Close(ctx, "session-1", opened.Version, time.Now()); !errors.Is(err, application.ErrInvalidSession) {
		t.Fatalf("tutup langsung diterima: %v", err)
	}
}

func TestCurrentSessionReportsAbsenceDistinctly(t *testing.T) {
	sessions, _ := sessionFixture(t)
	if _, err := sessions.Current(context.Background()); !errors.Is(err, application.ErrNoOpenSession) {
		t.Fatalf("tidak ada shift harus punya error sendiri: %v", err)
	}
}
