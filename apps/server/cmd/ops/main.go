// Command ops runs backup, verify, restore, reconcile and create-admin for the operator.
// Secrets come from the environment, never from flags (flags show up in ps).
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/backup"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/postgres"
)

const usage = `pakai: ops <perintah>
  backup     DATABASE_URL, BACKUP_DIR; opsional MEDIA_DIR, AGE_RECIPIENTS (pisah koma) + OFFSITE_REMOTE
  verify     <berkas.dump>
  restore    <berkas.dump>  RESTORE_DATABASE_URL (harus database kosong); opsional RESTORE_MEDIA_DIR (kosong/belum ada)
  reconcile  DATABASE_URL (sumber) dan RESTORE_DATABASE_URL (hasil restore)
  create-admin  DATABASE_URL, ADMIN_USERNAME, ADMIN_PASSWORD; opsional ADMIN_NAME. Hanya bila belum ada pengguna`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	flag.CommandLine.Parse(os.Args[2:])
	if err := run(ctx, os.Args[1], flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "gagal:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cmd string, args []string) error {
	tools := backup.Tools{PGBin: os.Getenv("PGBIN")}
	switch cmd {
	case "backup":
		url, dir := os.Getenv("DATABASE_URL"), os.Getenv("BACKUP_DIR")
		if url == "" || dir == "" {
			return fmt.Errorf("DATABASE_URL dan BACKUP_DIR wajib")
		}
		pool, err := postgres.Open(ctx, url)
		if err != nil {
			return err
		}
		snap, err := backup.TakeSnapshot(ctx, pool)
		pool.Close()
		if err != nil {
			return err
		}
		m, err := tools.Create(ctx, url, dir, os.Getenv("APP_VERSION"), snap.SchemaVersion, time.Now())
		if err != nil {
			return err
		}
		if m, err = backup.Media(dir, m, os.Getenv("MEDIA_DIR")); err != nil {
			return err
		}
		if keys := os.Getenv("AGE_RECIPIENTS"); keys != "" {
			if m, err = backup.Encrypt(ctx, dir, m, strings.Split(keys, ",")); err != nil {
				return err
			}
			if remote := os.Getenv("OFFSITE_REMOTE"); remote != "" {
				if err := backup.Offsite(ctx, dir, m, remote); err != nil {
					return fmt.Errorf("offsite belum terverifikasi, backup lama dipertahankan: %w", err)
				}
			}
		}
		// Retention runs last: older backups are only removed once this one verified.
		removed, err := backup.Prune(dir, 30, time.Now())
		if err != nil {
			return err
		}
		return print(map[string]any{"manifest": m, "snapshot": snap, "pruned": removed})
	case "verify":
		m, dir, err := manifestArg(args)
		if err != nil {
			return err
		}
		if err := tools.Verify(ctx, dir, m); err != nil {
			return err
		}
		return print(map[string]any{"verified": m.File})
	case "restore":
		m, dir, err := manifestArg(args)
		if err != nil {
			return err
		}
		target := os.Getenv("RESTORE_DATABASE_URL")
		if target == "" || target == os.Getenv("DATABASE_URL") {
			return fmt.Errorf("RESTORE_DATABASE_URL wajib dan tidak boleh sama dengan DATABASE_URL")
		}
		if err := tools.Restore(ctx, dir, m, target); err != nil {
			return err
		}
		if media := os.Getenv("RESTORE_MEDIA_DIR"); media != "" {
			if err := backup.RestoreMedia(dir, m, media); err != nil {
				return err
			}
		} else if m.Media != "" {
			fmt.Fprintln(os.Stderr, "peringatan: backup memuat media, set RESTORE_MEDIA_DIR untuk memulihkannya")
		}
		pool, err := postgres.Open(ctx, target)
		if err != nil {
			return err
		}
		defer pool.Close()
		epoch, err := backup.Rearm(ctx, pool)
		if err != nil {
			return err
		}
		return print(map[string]any{"restored": m.File, "new_sync_epoch": epoch})
	case "create-admin":
		url := os.Getenv("DATABASE_URL")
		if url == "" {
			return fmt.Errorf("DATABASE_URL wajib")
		}
		pool, err := postgres.Open(ctx, url)
		if err != nil {
			return err
		}
		defer pool.Close()
		var n int
		if err := pool.QueryRow(ctx, `select count(*) from staff_users`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("sudah ada %d pengguna; tambah lewat aplikasi", n)
		}
		raw := make([]byte, 16)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		id := hex.EncodeToString(raw)
		name := os.Getenv("ADMIN_NAME")
		if name == "" {
			name = "Admin"
		}
		// The first admin audits itself: audit_log needs an existing actor.
		u, err := application.NewUserAdminService(postgres.NewTransactionRunner(pool), postgres.NewUserAdminRepository(postgres.NewTransactionRunner(pool))).Create(ctx,
			application.CreateUserCommand{ID: id, Username: os.Getenv("ADMIN_USERNAME"), Name: name, Role: domain.Admin, Password: os.Getenv("ADMIN_PASSWORD"), ActorID: id, ActorRole: string(domain.Admin)})
		if err != nil {
			return fmt.Errorf("username 3-50 huruf kecil/angka/._-, password 8+ karakter: %w", err)
		}
		// The app opens sessions on "drawer" and counts "cafe"; a fresh database has neither.
		if _, err := pool.Exec(ctx, `insert into cash_accounts(id,name,kind) values('drawer','Laci kasir','drawer'),('cafe','Kas kafe','cafe') on conflict(id) do nothing`); err != nil {
			return err
		}
		return print(map[string]any{"created": u.Username, "role": u.Role, "cash_accounts": []string{"drawer", "cafe"}})
	case "reconcile":
		src, dst := os.Getenv("DATABASE_URL"), os.Getenv("RESTORE_DATABASE_URL")
		if src == "" || dst == "" {
			return fmt.Errorf("DATABASE_URL dan RESTORE_DATABASE_URL wajib")
		}
		a, err := snapshot(ctx, src)
		if err != nil {
			return err
		}
		b, err := snapshot(ctx, dst)
		if err != nil {
			return err
		}
		diff := backup.Diff(a, b)
		if err := print(map[string]any{"source": a, "restored": b, "differences": diff}); err != nil {
			return err
		}
		if len(diff) > 0 {
			return fmt.Errorf("%d perbedaan", len(diff))
		}
		return nil
	}
	fmt.Fprintln(os.Stderr, usage)
	return fmt.Errorf("perintah tidak dikenal: %s", cmd)
}

func snapshot(ctx context.Context, url string) (backup.Snapshot, error) {
	pool, err := postgres.Open(ctx, url)
	if err != nil {
		return backup.Snapshot{}, err
	}
	defer pool.Close()
	return backup.TakeSnapshot(ctx, pool)
}

func manifestArg(args []string) (backup.Manifest, string, error) {
	if len(args) != 1 {
		return backup.Manifest{}, "", fmt.Errorf("sebutkan satu berkas .dump")
	}
	m, err := backup.Load(args[0])
	return m, filepath.Dir(args[0]), err
}

func print(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
