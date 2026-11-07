package postgres

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/application"
	"golang.org/x/crypto/bcrypt"
)

func authFixture(t *testing.T) (*application.AuthService, *pgxpool.Pool) {
	t.Helper()
	runner, pool := openTransactionTest(t)
	truncateAllTest(t, pool)
	hash, err := bcrypt.GenerateFromPassword([]byte("rahasia-benar"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `
		insert into staff_users(id,username,name,role,password_hash,active)
		values('staff-1','kasir','Kasir','cashier',$1,true),
		      ('staff-2','mantan','Mantan','cashier',$1,false)`, string(hash)); err != nil {
		t.Fatal(err)
	}
	return application.NewAuthService(runner, NewAuthRepository(runner)), pool
}

func login(id, username, password string, at time.Time) application.LoginCommand {
	return application.LoginCommand{
		SessionID: id, Username: username, Password: password,
		Token: "token-" + id, DeviceID: "tablet-1", At: at,
	}
}

// Kata sandi tidak pernah dibandingkan apa adanya, dan token sesi hanya
// tersimpan sebagai sidik jari.
func TestLoginStoresNoUsableSecret(t *testing.T) {
	auth, pool := authFixture(t)
	ctx := context.Background()
	user, err := auth.Login(ctx, login("sess-1", "kasir", "rahasia-benar", time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "staff-1" {
		t.Fatalf("pengguna salah: %+v", user)
	}
	var stored []byte
	if err := pool.QueryRow(ctx, `select token_hash from staff_sessions where id='sess-1'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) == "token-sess-1" {
		t.Fatal("token tersimpan apa adanya")
	}
	back, err := auth.Authenticate(ctx, "token-sess-1", time.Now())
	if err != nil || back.ID != "staff-1" {
		t.Fatalf("sesi tidak dikenali: %+v %v", back, err)
	}
}

// Salah sandi, akun tidak ada, dan akun nonaktif harus terasa sama supaya
// penebak tidak belajar nama pengguna mana yang nyata.
func TestLoginGivesOneAnswerForEveryWrongAttempt(t *testing.T) {
	auth, _ := authFixture(t)
	ctx := context.Background()
	for _, attempt := range []application.LoginCommand{
		login("s1", "kasir", "sandi-salah", time.Now()),
		login("s2", "tidak-ada", "apa-saja", time.Now()),
		login("s3", "mantan", "rahasia-benar", time.Now()),
	} {
		if _, err := auth.Login(ctx, attempt); !errors.Is(err, application.ErrInvalidCredentials) {
			t.Fatalf("jawaban berbeda untuk %s: %v", attempt.Username, err)
		}
	}
}

func TestLoginLocksAfterRepeatedFailures(t *testing.T) {
	auth, _ := authFixture(t)
	ctx := context.Background()
	now := time.Now()
	for i := 0; i < application.MaxLoginFailures; i++ {
		if _, err := auth.Login(ctx, login("s", "kasir", "salah", now)); !errors.Is(err, application.ErrInvalidCredentials) {
			t.Fatalf("percobaan %d: %v", i, err)
		}
	}
	// Sandi benar pun ditolak selama terkunci.
	if _, err := auth.Login(ctx, login("s", "kasir", "rahasia-benar", now)); !errors.Is(err, application.ErrAccountLocked) {
		t.Fatalf("akun tidak terkunci: %v", err)
	}
	after := now.Add(application.LoginLockout + time.Minute)
	if _, err := auth.Login(ctx, login("sess-ok", "kasir", "rahasia-benar", after)); err != nil {
		t.Fatalf("kunci tidak kedaluwarsa: %v", err)
	}
}

// Satu login yang berhasil membersihkan hitungan gagal, jadi kesalahan ketik
// pagi hari tidak menumpuk sampai mengunci kasir sore hari.
func TestSuccessfulLoginClearsTheFailureCount(t *testing.T) {
	auth, pool := authFixture(t)
	ctx := context.Background()
	for i := 0; i < application.MaxLoginFailures-1; i++ {
		if _, err := auth.Login(ctx, login("s", "kasir", "salah", time.Now())); err == nil {
			t.Fatal("sandi salah diterima")
		}
	}
	if _, err := auth.Login(ctx, login("sess-1", "kasir", "rahasia-benar", time.Now())); err != nil {
		t.Fatal(err)
	}
	var rows int
	if err := pool.QueryRow(ctx, `select count(*) from login_attempts where username='kasir'`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Fatalf("hitungan gagal tidak dibersihkan: %d", rows)
	}
}

// Dua tebakan bersamaan tidak boleh saling menutupi sehingga keduanya lolos
// dari penguncian.
func TestConcurrentGuessesStillCountTowardsTheLock(t *testing.T) {
	auth, pool := authFixture(t)
	var wait sync.WaitGroup
	for i := 0; i < application.MaxLoginFailures; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, _ = auth.Login(context.Background(), login("s", "kasir", "salah", time.Now()))
		}()
	}
	wait.Wait()
	var failures int
	var locked *time.Time
	if err := pool.QueryRow(context.Background(), `select failures, locked_until from login_attempts where username='kasir'`).Scan(&failures, &locked); err != nil {
		t.Fatal(err)
	}
	if locked == nil && failures < application.MaxLoginFailures {
		t.Fatalf("tebakan bersamaan hilang dari hitungan: %d", failures)
	}
}

func TestStaffSessionExpiresWhenIdleAndWhenTooOld(t *testing.T) {
	auth, _ := authFixture(t)
	ctx := context.Background()
	start := time.Now()
	if _, err := auth.Login(ctx, login("sess-1", "kasir", "rahasia-benar", start)); err != nil {
		t.Fatal(err)
	}
	idle := start.Add(application.StaffIdleTimeout + time.Minute)
	if _, err := auth.Authenticate(ctx, "token-sess-1", idle); !errors.Is(err, application.ErrSessionInvalid) {
		t.Fatalf("sesi menganggur masih hidup: %v", err)
	}

	if _, err := auth.Login(ctx, login("sess-2", "kasir", "rahasia-benar", start)); err != nil {
		t.Fatal(err)
	}
	// Dipakai terus sepanjang hari tetap harus berakhir.
	at := start
	for at.Before(start.Add(application.StaffAbsoluteTimeout)) {
		at = at.Add(application.StaffIdleTimeout - time.Minute)
		if at.After(start.Add(application.StaffAbsoluteTimeout)) {
			break
		}
		if _, err := auth.Authenticate(ctx, "token-sess-2", at); err != nil {
			t.Fatalf("sesi aktif putus terlalu cepat di %v: %v", at.Sub(start), err)
		}
	}
	tooOld := start.Add(application.StaffAbsoluteTimeout + time.Minute)
	if _, err := auth.Authenticate(ctx, "token-sess-2", tooOld); !errors.Is(err, application.ErrSessionInvalid) {
		t.Fatalf("sesi melewati batas harian masih hidup: %v", err)
	}
}

func TestLogoutAndRevokeEndSessions(t *testing.T) {
	auth, _ := authFixture(t)
	ctx := context.Background()
	if _, err := auth.Login(ctx, login("sess-1", "kasir", "rahasia-benar", time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := auth.Logout(ctx, "token-sess-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authenticate(ctx, "token-sess-1", time.Now()); !errors.Is(err, application.ErrSessionInvalid) {
		t.Fatalf("sesi masih hidup setelah keluar: %v", err)
	}

	// Menonaktifkan akun harus mematikan semua tablet orang itu sekaligus.
	if _, err := auth.Login(ctx, login("sess-2", "kasir", "rahasia-benar", time.Now())); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Login(ctx, login("sess-3", "kasir", "rahasia-benar", time.Now())); err != nil {
		t.Fatal(err)
	}
	if err := auth.RevokeUser(ctx, "staff-1", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"token-sess-2", "token-sess-3"} {
		if _, err := auth.Authenticate(ctx, token, time.Now()); !errors.Is(err, application.ErrSessionInvalid) {
			t.Fatalf("%s masih hidup setelah akun dicabut: %v", token, err)
		}
	}
}
