package backup

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/jackc/pgx/v5/pgxpool"
)

func (t Tools) Restore(ctx context.Context, dir string, m Manifest, targetURL string) error {
	if err := t.Verify(ctx, dir, m); err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, targetURL)
	if err != nil {
		return err
	}
	var tables int
	err = pool.QueryRow(ctx, `select count(*) from information_schema.tables where table_schema='public'`).Scan(&tables)
	pool.Close()
	if err != nil {
		return err
	}
	if tables != 0 {
		return fmt.Errorf("restore target is not empty (%d tables)", tables)
	}
	_, err = run(ctx, t.bin("pg_restore"), "--no-owner", "--no-privileges", "--exit-on-error", "--dbname="+targetURL, filepath.Join(dir, m.File))
	return err
}

// Payments, refunds, dispatch and print are never replayed; other jobs are idempotent by id.
func Rearm(ctx context.Context, pool *pgxpool.Pool) (newEpoch string, err error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err = tx.QueryRow(ctx, `update publication_state set epoch=gen_random_uuid()::text returning epoch`).Scan(&newEpoch); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `update outbox_jobs set status='pending', locked_at=null, locked_by=null where status='running'`); err != nil {
		return "", err
	}
	return newEpoch, tx.Commit(ctx)
}
