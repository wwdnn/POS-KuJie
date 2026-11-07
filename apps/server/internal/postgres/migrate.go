package postgres

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

const migrationLockID int64 = 804574106818

func Migrate(ctx context.Context, pool *pgxpool.Pool) error {
	entries, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(entries)

	for _, path := range entries {
		if err := applyMigration(ctx, pool, path); err != nil {
			return err
		}
	}
	return nil
}

func applyMigration(ctx context.Context, pool *pgxpool.Pool, path string) error {
	name := strings.TrimPrefix(path, "migrations/")
	versionText, _, ok := strings.Cut(name, "_")
	if !ok {
		return fmt.Errorf("invalid migration filename %q", name)
	}
	version, err := strconv.ParseInt(versionText, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid migration version %q: %w", name, err)
	}
	sql, err := migrationFiles.ReadFile(path)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(sql)
	checksum := hex.EncodeToString(digest[:])

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock($1)", migrationLockID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `create table if not exists schema_migrations (
		version bigint primary key,
		name text not null,
		checksum text not null,
		applied_at timestamptz not null default now()
	)`); err != nil {
		return err
	}

	var stored string
	err = tx.QueryRow(ctx, "select checksum from schema_migrations where version=$1", version).Scan(&stored)
	if err == nil {
		if stored != checksum {
			return fmt.Errorf("migration %04d checksum mismatch", version)
		}
		return tx.Commit(ctx)
	}
	if err != pgx.ErrNoRows {
		return err
	}
	if _, err := tx.Exec(ctx, string(sql)); err != nil {
		return fmt.Errorf("apply migration %s: %w", name, err)
	}
	if _, err := tx.Exec(ctx, "insert into schema_migrations(version,name,checksum) values($1,$2,$3)", version, name, checksum); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
