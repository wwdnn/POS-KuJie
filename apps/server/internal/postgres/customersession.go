package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type CustomerSessionRepository struct {
	transactions *TransactionRunner
	payments     *PaymentRepository
}

func NewCustomerSessionRepository(transactions *TransactionRunner) *CustomerSessionRepository {
	return &CustomerSessionRepository{transactions: transactions, payments: NewPaymentRepository(transactions)}
}

func (r *CustomerSessionRepository) TableExists(ctx context.Context, tableID string) (bool, error) {
	var exists bool
	err := r.transactions.QueryRow(ctx, `select exists(select 1 from cafe_tables where id=$1 and active)`, tableID).Scan(&exists)
	return exists, err
}

func (r *CustomerSessionRepository) SaveSession(ctx context.Context, id, tableID string, tokenHash []byte, createdAt, expiresAt time.Time) error {
	_, err := r.transactions.Exec(ctx, `insert into customer_sessions(id,table_id,token_hash,created_at,expires_at)
		values($1,nullif($2,''),$3,$4,$5)`, id, tableID, tokenHash, createdAt, expiresAt)
	return err
}

// Both lookups filter on expiry and revocation in SQL rather than in Go, so
// no caller can forget the check and hand an expired session a live table.
func (r *CustomerSessionRepository) SessionByID(ctx context.Context, id string, now time.Time) (application.CustomerSession, error) {
	return r.one(ctx, `select id,coalesce(table_id,'') from customer_sessions
		where id=$1 and revoked_at is null and expires_at > $2`, id, now)
}

func (r *CustomerSessionRepository) SessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (application.CustomerSession, error) {
	return r.one(ctx, `select id,coalesce(table_id,'') from customer_sessions
		where token_hash=$1 and revoked_at is null and expires_at > $2`, tokenHash, now)
}

func (r *CustomerSessionRepository) one(ctx context.Context, sql string, args ...any) (application.CustomerSession, error) {
	var session application.CustomerSession
	err := r.transactions.QueryRow(ctx, sql, args...).Scan(&session.ID, &session.TableID)
	if errors.Is(err, pgx.ErrNoRows) {
		return application.CustomerSession{}, application.ErrSessionNotFound
	}
	return session, err
}

func (r *CustomerSessionRepository) LockOrderForClaim(ctx context.Context, orderID string) (*domain.Order, error) {
	order, err := r.payments.LockOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	var deadline *time.Time
	if err := r.transactions.QueryRow(ctx, `select checkout_deadline_at from orders where id=$1`, orderID).Scan(&deadline); err != nil {
		return nil, err
	}
	if deadline != nil {
		order.Checkout.DeadlineAt = *deadline
	}
	return order, nil
}

func (r *CustomerSessionRepository) MarkAwaitingVerification(ctx context.Context, orderID string, expectedVersion int64) (int64, error) {
	return r.bump(ctx, `update orders set order_status='awaiting_verification', updated_at=now(), version=version+1
		where id=$1 and version=$2 returning version`, orderID, expectedVersion)
}

func (r *CustomerSessionRepository) MarkExpired(ctx context.Context, orderID string, accessUntil time.Time, expectedVersion int64) (int64, error) {
	return r.bump(ctx, `update orders set order_status='expired', access_until=$1, updated_at=now(), version=version+1
		where id=$2 and version=$3 returning version`, accessUntil, orderID, expectedVersion)
}

func (r *CustomerSessionRepository) bump(ctx context.Context, sql string, args ...any) (int64, error) {
	var version int64
	err := r.transactions.QueryRow(ctx, sql, args...).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, application.ErrNotAwaitingClaim
	}
	if err != nil {
		return 0, err
	}
	// Every bump statement ends in `where id=$N and version=$M`, so the order id is the arg before the version.
	return version, r.transactions.publishOrder(ctx, args[len(args)-2].(string))
}

var _ application.CustomerSessionRepository = (*CustomerSessionRepository)(nil)
