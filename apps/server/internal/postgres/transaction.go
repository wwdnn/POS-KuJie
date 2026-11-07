package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/application"
)

var ErrTransactionRequired = errors.New("postgres transaction required")

type transactionContextKey struct{}

type TransactionRunner struct {
	pool *pgxpool.Pool
}

func NewTransactionRunner(pool *pgxpool.Pool) *TransactionRunner {
	return &TransactionRunner{pool: pool}
}

func (r *TransactionRunner) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	// Nested call joins the outer transaction: a second one would take its
	// own connection and block forever on locks the outer already holds.
	if _, ok := ctx.Value(transactionContextKey{}).(pgx.Tx); ok {
		return fn(ctx)
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := fn(context.WithValue(ctx, transactionContextKey{}, tx)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *TransactionRunner) Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error) {
	tx, ok := ctx.Value(transactionContextKey{}).(pgx.Tx)
	if !ok {
		return pgconn.CommandTag{}, ErrTransactionRequired
	}
	return tx.Exec(ctx, sql, arguments...)
}

func (r *TransactionRunner) QueryRow(ctx context.Context, sql string, arguments ...any) pgx.Row {
	tx, ok := ctx.Value(transactionContextKey{}).(pgx.Tx)
	if !ok {
		return errorRow{ErrTransactionRequired}
	}
	return tx.QueryRow(ctx, sql, arguments...)
}

func (r *TransactionRunner) Query(ctx context.Context, sql string, arguments ...any) (pgx.Rows, error) {
	tx, ok := ctx.Value(transactionContextKey{}).(pgx.Tx)
	if !ok {
		return nil, ErrTransactionRequired
	}
	return tx.Query(ctx, sql, arguments...)
}

type errorRow struct{ err error }

func (r errorRow) Scan(...any) error { return r.err }

var _ application.TransactionRunner = (*TransactionRunner)(nil)
