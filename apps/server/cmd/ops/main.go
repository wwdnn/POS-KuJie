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

	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"github.com/thekujie/server/internal/backup"
	"github.com/thekujie/server/internal/config"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"github.com/thekujie/server/internal/usecase"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

// open connects to url through the shared config (pool sizing, logging). Fatal on failure, like the web process.
func open(v *viper.Viper, log *logrus.Logger, url string) *gorm.DB {
	c := viper.New()
	for _, k := range v.AllKeys() {
		c.Set(k, v.Get(k))
	}
	c.Set("database.url", url)
	return config.NewDatabase(c, log)
}

func closeDB(db *gorm.DB) {
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.Close()
	}
}

func run(ctx context.Context, cmd string, args []string) error {
	switch cmd {
	case "backup", "verify", "restore", "create-admin", "reconcile":
	default:
		fmt.Fprintln(os.Stderr, usage)
		return fmt.Errorf("perintah tidak dikenal: %s", cmd)
	}
	// verify never touches a database, so it must not need DATABASE_URL (NewDatabase is fatal without it).
	if cmd == "verify" {
		return verify(ctx, args)
	}
	v := config.NewViper()
	log := config.NewLogger(v)
	url := v.GetString("database.url")
	tools := backup.Tools{PGBin: os.Getenv("PGBIN")}
	switch cmd {
	case "backup":
		dir := os.Getenv("BACKUP_DIR")
		if url == "" || dir == "" {
			return fmt.Errorf("DATABASE_URL dan BACKUP_DIR wajib")
		}
		db := open(v, log, url)
		snap, err := backup.TakeSnapshotDB(ctx, db)
		closeDB(db)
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
	case "restore":
		m, dir, err := manifestArg(args)
		if err != nil {
			return err
		}
		target := os.Getenv("RESTORE_DATABASE_URL")
		if target == "" || target == url {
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
		db := open(v, log, target)
		defer closeDB(db)
		epoch, err := backup.RearmDB(ctx, db)
		if err != nil {
			return err
		}
		return print(map[string]any{"restored": m.File, "new_sync_epoch": epoch})
	case "create-admin":
		if url == "" {
			return fmt.Errorf("DATABASE_URL wajib")
		}
		db := open(v, log, url)
		defer closeDB(db)
		return createAdmin(ctx, db, log, v)
	case "reconcile":
		dst := os.Getenv("RESTORE_DATABASE_URL")
		if url == "" || dst == "" {
			return fmt.Errorf("DATABASE_URL dan RESTORE_DATABASE_URL wajib")
		}
		a, err := snapshot(ctx, v, log, url)
		if err != nil {
			return err
		}
		b, err := snapshot(ctx, v, log, dst)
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
	}
	return nil
}

func verify(ctx context.Context, args []string) error {
	m, dir, err := manifestArg(args)
	if err != nil {
		return err
	}
	if err := (backup.Tools{PGBin: os.Getenv("PGBIN")}).Verify(ctx, dir, m); err != nil {
		return err
	}
	return print(map[string]any{"verified": m.File})
}

func createAdmin(ctx context.Context, db *gorm.DB, log *logrus.Logger, v *viper.Viper) error {
	var n int64
	if err := db.WithContext(ctx).Table("staff_users").Count(&n).Error; err != nil {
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
	users := usecase.NewUserAdminUseCase(db, log, config.NewValidator(v), repository.NewUserAdminRepository(), repository.NewAuthRepository())
	// The first admin audits itself: audit_log needs an existing actor.
	u, _, err := users.Create(ctx, &model.CreateUserRequest{ID: id, Username: os.Getenv("ADMIN_USERNAME"), Name: name, Role: "admin",
		Password: os.Getenv("ADMIN_PASSWORD"), ActorID: id, ActorRole: "admin"})
	if err != nil {
		return fmt.Errorf("username 3-50 huruf kecil/angka/._-, password 8+ karakter: %w", err)
	}
	// The app opens sessions on "drawer" and counts "cafe"; a fresh database has neither.
	accounts := []map[string]any{{"id": "drawer", "name": "Laci kasir", "kind": "drawer"}, {"id": "cafe", "name": "Kas kafe", "kind": "cafe"}}
	if err := db.WithContext(ctx).Table("cash_accounts").Clauses(clause.OnConflict{DoNothing: true}).Create(accounts).Error; err != nil {
		return err
	}
	return print(map[string]any{"created": u.Username, "role": u.Role, "cash_accounts": []string{"drawer", "cafe"}})
}

func snapshot(ctx context.Context, v *viper.Viper, log *logrus.Logger, url string) (backup.Snapshot, error) {
	db := open(v, log, url)
	defer closeDB(db)
	return backup.TakeSnapshotDB(ctx, db)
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
