package postgres

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTransactionRunnerCommits(t *testing.T) {
	runner, pool := openTransactionTest(t)
	ctx := context.Background()
	defer pool.Exec(ctx, "delete from outbox_jobs where id='tx-commit'")

	if err := runner.WithinTransaction(ctx, func(ctx context.Context) error {
		_, err := runner.Exec(ctx, `insert into outbox_jobs(id,kind,payload) values('tx-commit','test','{}')`)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	var count int
	if err := pool.QueryRow(ctx, "select count(*) from outbox_jobs where id='tx-commit'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("count=%d", count)
	}
}

func TestTransactionRunnerRollsBackError(t *testing.T) {
	runner, pool := openTransactionTest(t)
	ctx := context.Background()
	defer pool.Exec(ctx, "delete from outbox_jobs where id='tx-rollback'")
	want := errors.New("stop")

	err := runner.WithinTransaction(ctx, func(ctx context.Context) error {
		if _, err := runner.Exec(ctx, `insert into outbox_jobs(id,kind,payload) values('tx-rollback','test','{}')`); err != nil {
			return err
		}
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("error=%v", err)
	}

	var count int
	if err := pool.QueryRow(ctx, "select count(*) from outbox_jobs where id='tx-rollback'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("count=%d", count)
	}
}

func TestTransactionRunnerRequiresTransactionContext(t *testing.T) {
	runner, _ := openTransactionTest(t)
	if _, err := runner.Exec(context.Background(), "select 1"); !errors.Is(err, ErrTransactionRequired) {
		t.Fatalf("error=%v", err)
	}
}

func openTransactionTest(t *testing.T) (*TransactionRunner, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	pool, err := Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return NewTransactionRunner(pool), pool
}
