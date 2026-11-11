package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type CorrectionRepository struct {
	transactions *TransactionRunner
	payments     *PaymentRepository
}

func NewCorrectionRepository(transactions *TransactionRunner) *CorrectionRepository {
	return &CorrectionRepository{transactions: transactions, payments: NewPaymentRepository(transactions)}
}

// LockOrder reuses the payment repository's reader so a correction sees the
// order exactly as the payment path does, including rounding and items.
func (r *CorrectionRepository) LockOrder(ctx context.Context, orderID string) (*domain.Order, error) {
	order, err := r.payments.LockOrder(ctx, orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrOrderNotFound
	}
	return order, err
}

// The expected version travels in the WHERE clause so two cashiers acting on
// the same order at once cannot both think they won.
func (r *CorrectionRepository) UpdatePaymentStatus(ctx context.Context, orderID string, status domain.PaymentStatus, accessUntil time.Time, expectedVersion int64) (int64, error) {
	return r.bump(ctx, `update orders set payment_status=$1, access_until=$2, updated_at=now(), version=version+1
		where id=$3 and version=$4 returning version`, string(status), accessUntil, orderID, expectedVersion)
}

func (r *CorrectionRepository) CancelOrder(ctx context.Context, orderID, reason string, accessUntil time.Time, expectedVersion int64) (int64, error) {
	return r.bump(ctx, `update orders set order_status='cancelled', cancel_reason=$1, access_until=$2, updated_at=now(), version=version+1
		where id=$3 and version=$4 returning version`, reason, accessUntil, orderID, expectedVersion)
}

// RaiseDue adds the price difference to the bill and reopens it as partial; the
// original payment stays, so paying the difference reuses the normal top-up path.
func (r *CorrectionRepository) RaiseDue(ctx context.Context, orderID string, amountRp, expectedVersion int64) (int64, error) {
	return r.bump(ctx, `update orders set total_rp=total_rp+$1, remaining_due_rp=$1, payment_status='partial', updated_at=now(), version=version+1
		where id=$2 and version=$3 returning version`, amountRp, orderID, expectedVersion)
}

func (r *CorrectionRepository) bump(ctx context.Context, sql string, args ...any) (int64, error) {
	var version int64
	err := r.transactions.QueryRow(ctx, sql, args...).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, application.ErrInvalidCorrection
	}
	if err != nil {
		return 0, err
	}
	// Every bump statement ends in `where id=$N and version=$M`, so the order id is the arg before the version.
	return version, r.transactions.publishOrder(ctx, args[len(args)-2].(string))
}

func (r *CorrectionRepository) SaveRefund(ctx context.Context, refund domain.Refund) error {
	_, err := r.transactions.Exec(ctx, `insert into refunds(id,order_id,status,reason,amount_rp,created_by,version)
		values($1,$2,$3,$4,$5,$6,1)`, refund.ID, refund.OrderID, refund.Status, refund.Reason, refund.AmountRp, refund.CreatedBy)
	return err
}

func (r *CorrectionRepository) RefundedTotal(ctx context.Context, orderID string) (total int64, err error) {
	err = r.transactions.QueryRow(ctx, `select coalesce(sum(amount_rp),0) from refunds where order_id=$1`, orderID).Scan(&total)
	return total, err
}

func (r *CorrectionRepository) SaveCorrection(ctx context.Context, correction domain.Correction, refundID string) error {
	_, err := r.transactions.Exec(ctx, `insert into order_corrections(id,order_id,created_by,kind,reason,amount_rp,item_lines,refund_id,created_at)
		values($1,$2,$3,$4,$5,$6,$7,nullif($8,''),$9)`,
		correction.ID, correction.OrderID, correction.CreatedBy, correction.Kind, correction.Reason,
		correction.AmountRp, correction.ItemLines, refundID, correction.CreatedAt)
	return err
}

func (r *CorrectionRepository) CorrectionsForOrder(ctx context.Context, orderID string) ([]domain.Correction, error) {
	rows, err := r.transactions.Query(ctx, `select id,order_id,created_by,kind,reason,amount_rp,item_lines,created_at
		from order_corrections where order_id=$1 order by created_at, id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	corrections := make([]domain.Correction, 0, 4)
	for rows.Next() {
		var correction domain.Correction
		if err := rows.Scan(&correction.ID, &correction.OrderID, &correction.CreatedBy, &correction.Kind,
			&correction.Reason, &correction.AmountRp, &correction.ItemLines, &correction.CreatedAt); err != nil {
			return nil, err
		}
		corrections = append(corrections, correction)
	}
	return corrections, rows.Err()
}

var _ application.CorrectionRepository = (*CorrectionRepository)(nil)
