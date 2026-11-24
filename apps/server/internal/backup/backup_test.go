package backup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const pgBin = "/Library/PostgreSQL/16/bin"

// drillDB returns a pool on the test database. The drill wipes this schema, so
// it refuses anything whose name is not clearly a test database.
func drillDB(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	if !strings.Contains(url, "_test") {
		t.Fatal("restore drill wipes the schema; refusing a non-test database")
	}
	if _, err := os.Stat(pgBin + "/pg_dump"); err != nil {
		t.Skip("pg_dump not installed at " + pgBin)
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	migrate(t, url)
	return pool, url
}

// migrate applies db/migrations through the same runner the apps use (GORM, config.Migrate).
func migrate(t *testing.T, url string) {
	t.Helper()
	gdb, err := gorm.Open(postgres.Open(url), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		defer sqlDB.Close()
	}
	if err := config.Migrate(gdb); err != nil {
		t.Fatalf("migration: %v", err)
	}
}

func seedMoney(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`truncate staff_users, cash_accounts, outbox_jobs, change_log restart identity cascade`,
		`insert into staff_users(id,username,name,role,password_hash) values('u1','u1','U','admin','x')`,
		`insert into cash_accounts(id,name,kind) values('drawer','Laci','drawer')`,
		`insert into operational_sessions(id,status,cash_account_id,opened_by,opened_at,version) values('s1','active_accepting','drawer','u1',now(),1)`,
		`insert into cash_ledger_entries(id,cash_account_id,operational_session_id,direction,amount_rp,kind,reason,actor_id,actor_role) values
			('l1','drawer','s1','in',150000,'opening','x','u1','admin'),('l2','drawer','s1','out',25000,'expense','x','u1','admin')`,
		`insert into outbox_jobs(id,kind,payload,status,locked_by,locked_at) values('j1','k','{}','running','dead-worker',now()),('j2','k','{}','done',null,null)`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	pool.Exec(ctx, `delete from operational_sessions where id<>'s1'`)
}

func TestBackupRestoreDrillReconcilesAndRearms(t *testing.T) {
	pool, url := drillDB(t)
	seedMoney(t, pool)
	ctx := context.Background()
	dir := t.TempDir()
	tools := Tools{PGBin: pgBin}
	source, err := TakeSnapshot(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if source.LedgerInRp != 150000 || source.LedgerOutRp != 25000 {
		t.Fatalf("seed money wrong: %+v", source)
	}
	var oldEpoch string
	pool.QueryRow(ctx, `select epoch from publication_state`).Scan(&oldEpoch)

	m, err := tools.Create(ctx, url, dir, "test", source.SchemaVersion, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if m.SHA256 == "" || m.SizeBytes == 0 || m.SchemaVersion == 0 {
		t.Fatalf("manifest incomplete: %+v", m)
	}
	if loaded, err := Load(filepath.Join(dir, m.File)); err != nil || loaded.SHA256 != m.SHA256 {
		t.Fatalf("manifest not on disk: %v", err)
	}

	// Disaster: the database is gone. Restore must refuse a non-empty target first.
	if err := tools.Restore(ctx, dir, m, url); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("restore over live data must be refused, got %v", err)
	}
	if _, err := pool.Exec(ctx, `drop schema public cascade; create schema public`); err != nil {
		t.Fatal(err)
	}
	if err := tools.Restore(ctx, dir, m, url); err != nil {
		t.Fatal(err)
	}
	restored, err := TakeSnapshot(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if diff := Diff(source, restored); len(diff) != 0 {
		t.Fatalf("restore is not faithful: %v", diff)
	}

	epoch, err := Rearm(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if epoch == "" || epoch == oldEpoch {
		t.Fatalf("epoch must change after restore: %q -> %q", oldEpoch, epoch)
	}
	var status string
	var by *string
	pool.QueryRow(ctx, `select status, locked_by from outbox_jobs where id='j1'`).Scan(&status, &by)
	if status != "pending" || by != nil {
		t.Fatalf("in-flight job not released: %s %v", status, by)
	}
	pool.QueryRow(ctx, `select status from outbox_jobs where id='j2'`).Scan(&status)
	if status != "done" {
		t.Fatal("finished job was replayed")
	}
	// The app must still start on the restored schema.
	migrate(t, url)
	// The GORM variants (cmd/ops) must read the same snapshot as the pgx ones.
	gdb, err := gorm.Open(postgres.Open(url), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if viaGorm, err := TakeSnapshotDB(ctx, gdb); err != nil || len(Diff(restored, viaGorm)) != 0 {
		t.Fatalf("TakeSnapshotDB differs: %v %v", err, Diff(restored, viaGorm))
	}
	exec := func(q string) { pool.Exec(ctx, q) }
	exec(`update outbox_jobs set status='running', locked_by='dead-worker', locked_at=now() where id='j1'`)
	if _, err := RearmDB(ctx, gdb); err != nil {
		t.Fatal(err)
	}
	pool.QueryRow(ctx, `select status, locked_by from outbox_jobs where id='j1'`).Scan(&status, &by)
	if status != "pending" || by != nil {
		t.Fatalf("RearmDB did not release the in-flight job: %s %v", status, by)
	}
}

func TestDiffCatchesMissingRowsAndMoney(t *testing.T) {
	a := Snapshot{Counts: map[string]int64{"payments": 3}, PaymentsRp: 100}
	b := Snapshot{Counts: map[string]int64{"payments": 2}, PaymentsRp: 70}
	d := strings.Join(Diff(a, b), ";")
	if !strings.Contains(d, "payments: 3 != 2") || !strings.Contains(d, "payments_rp: 100 != 70") {
		t.Fatalf("diff = %q", d)
	}
	if len(Diff(a, a)) != 0 {
		t.Fatal("identical snapshots must not differ")
	}
}

func TestVerifyDetectsCorruptionAndFailedBackupLeavesOldOne(t *testing.T) {
	pool, url := drillDB(t)
	seedMoney(t, pool)
	ctx := context.Background()
	dir := t.TempDir()
	tools := Tools{PGBin: pgBin}
	good, err := tools.Create(ctx, url, dir, "t", 1, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tools.Create(ctx, "postgresql://nobody@127.0.0.1:1/none", dir, "t", 1, time.Now()); err == nil {
		t.Fatal("backup of an unreachable database reported success")
	}
	entries, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(entries) != 2 {
		t.Fatalf("failed run left debris or removed the good backup: %v", entries)
	}
	if err := tools.Verify(ctx, dir, good); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(filepath.Join(dir, good.File), os.O_WRONLY, 0)
	f.WriteAt([]byte("corrupt"), 20)
	f.Close()
	if err := tools.Verify(ctx, dir, good); err == nil {
		t.Fatal("corrupted backup passed verification")
	}
	if err := tools.Restore(ctx, dir, good, url); err == nil {
		t.Fatal("restore accepted a corrupted backup")
	}
}

func TestPruneKeepsNewestAndWithinRetention(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 7, 0, 0, 0, 0, time.UTC)
	for _, age := range []int{0, 10, 29, 31, 60} {
		at := now.AddDate(0, 0, -age)
		name := "thekujie-" + at.Format("20060102T150405Z") + ".dump"
		os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600)
		os.WriteFile(filepath.Join(dir, name+".manifest.json"), []byte(`{"file":"`+name+`","created_at":"`+at.Format(time.RFC3339)+`"}`), 0o600)
	}
	removed, err := Prune(dir, 30, now)
	if err != nil || len(removed) != 4 {
		t.Fatalf("removed=%v err=%v", removed, err)
	}
	left, _ := filepath.Glob(filepath.Join(dir, "*.dump"))
	if len(left) != 3 {
		t.Fatalf("left %v", left)
	}
	// Nothing recent: the single newest backup survives even when it is past retention.
	old := t.TempDir()
	for _, age := range []int{40, 50} {
		at := now.AddDate(0, 0, -age)
		name := "thekujie-" + at.Format("20060102T150405Z") + ".dump"
		os.WriteFile(filepath.Join(old, name), []byte("x"), 0o600)
		os.WriteFile(filepath.Join(old, name+".manifest.json"), []byte(`{"file":"`+name+`","created_at":"`+at.Format(time.RFC3339)+`"}`), 0o600)
	}
	Prune(old, 30, now)
	if left, _ := filepath.Glob(filepath.Join(old, "*.dump")); len(left) != 1 {
		t.Fatalf("must keep the newest, left %v", left)
	}
}

func TestEncryptOffsiteRoundTripWithAgeAndLocalRemote(t *testing.T) {
	for _, tool := range []string{"age", "age-keygen", "rclone"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " not installed")
		}
	}
	dir, remote := t.TempDir(), t.TempDir()
	keyFile := filepath.Join(t.TempDir(), "key.txt")
	if out, err := exec.Command("age-keygen", "-o", keyFile).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	pub, _ := exec.Command("age-keygen", "-y", keyFile).Output()
	plain := []byte("money data")
	m := Manifest{File: "thekujie-x.dump"}
	os.WriteFile(filepath.Join(dir, m.File), plain, 0o600)
	ctx := context.Background()
	if err := Offsite(ctx, dir, m, remote); err == nil {
		t.Fatal("unencrypted backup went offsite")
	}
	m, err := Encrypt(ctx, dir, m, []string{strings.TrimSpace(string(pub))})
	if err != nil {
		t.Fatal(err)
	}
	if err := Offsite(ctx, dir, m, remote); err != nil {
		t.Fatal(err)
	}
	cipher, _ := os.ReadFile(filepath.Join(remote, m.Encrypted))
	if strings.Contains(string(cipher), "money data") {
		t.Fatal("offsite copy is readable without the private key")
	}
	out, err := exec.Command("age", "--decrypt", "-i", keyFile, filepath.Join(remote, m.Encrypted)).Output()
	if err != nil || string(out) != "money data" {
		t.Fatalf("decrypt = %q %v", out, err)
	}
	// A truncated remote copy must not count as verified.
	os.WriteFile(filepath.Join(remote, m.Encrypted), []byte("cut"), 0o600)
	m2 := m
	m2.EncryptedSHA = strings.Repeat("0", 64)
	if err := Offsite(ctx, dir, m2, remote); err == nil {
		t.Fatal("checksum mismatch accepted")
	}
}
