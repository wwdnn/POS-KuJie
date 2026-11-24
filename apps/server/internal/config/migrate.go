package config

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/thekujie/server/db"
	"gorm.io/gorm"
)

const migrationLockID int64 = 804574106818

// Migrate applies db/migrations in order. Same table, lock and checksum as the
// previous runner, so already-applied databases stay valid (never edit an applied file).
func Migrate(gdb *gorm.DB) error {
	entries, err := fs.Glob(db.Files, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(entries)
	for _, path := range entries {
		if err := applyMigration(gdb, path); err != nil {
			return err
		}
	}
	return nil
}

func applyMigration(gdb *gorm.DB, path string) error {
	name := strings.TrimPrefix(path, "migrations/")
	versionText, _, ok := strings.Cut(name, "_")
	if !ok {
		return fmt.Errorf("invalid migration filename %q", name)
	}
	version, err := strconv.ParseInt(versionText, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid migration version %q: %w", name, err)
	}
	sql, err := db.Files.ReadFile(path)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(sql)
	checksum := hex.EncodeToString(digest[:])

	return gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("select pg_advisory_xact_lock(?)", migrationLockID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`create table if not exists schema_migrations (
			version bigint primary key,
			name text not null,
			checksum text not null,
			applied_at timestamptz not null default now()
		)`).Error; err != nil {
			return err
		}
		var stored []string
		if err := tx.Raw("select checksum from schema_migrations where version=?", version).Scan(&stored).Error; err != nil {
			return err
		}
		if len(stored) > 0 {
			if stored[0] != checksum {
				return fmt.Errorf("migration %04d checksum mismatch", version)
			}
			return nil
		}
		if err := tx.Exec(string(sql)).Error; err != nil {
			return fmt.Errorf("apply migration %s: %w", name, err)
		}
		return tx.Exec("insert into schema_migrations(version,name,checksum) values(?,?,?)", version, name, checksum).Error
	})
}
