package postgres

import (
	"context"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type RefundRepository struct {
	transactions *TransactionRunner
	cash         *CashRepository
}

func NewRefundRepository(transactions *TransactionRunner) *RefundRepository {
	return &RefundRepository{transactions: transactions, cash: NewCashRepository(transactions)}
}

func (r *RefundRepository) LockRefund(ctx context.Context, id string) (*domain.Refund, error) {
	refund := &domain.Refund{}
	err := r.transactions.QueryRow(ctx, `select id,order_id,amount_rp,reason,status,created_by from refunds where id=$1 for update`, id).Scan(&refund.ID, &refund.OrderID, &refund.AmountRp, &refund.Reason, &refund.Status, &refund.CreatedBy)
	return refund, err
}

func (r *RefundRepository) LockCashAccount(ctx context.Context, id string) (*domain.CashAccount, error) {
	return r.cash.LockAccount(ctx, id)
}

func (r *RefundRepository) SaveRefundDisbursement(ctx context.Context, value domain.RefundDisbursement) error {
	_, err := r.transactions.Exec(ctx, `insert into refund_disbursements(id,refund_id,method,amount_rp,actor_id,actor_role,reference,created_at)
		values($1,$2,$3,$4,$5,$6,$7,$8)`, value.ID, value.RefundID, value.Method, value.AmountRp, value.ActorID, value.ActorRole, value.Reference, value.CreatedAt)
	return err
}

func (r *RefundRepository) SaveRefundCashMovement(ctx context.Context, movement domain.CashMovement, disbursementID string) error {
	_, err := r.transactions.Exec(ctx, `insert into cash_ledger_entries
		(id,cash_account_id,operational_session_id,refund_disbursement_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at)
		values($1,$2,nullif($3,''),$4,$5,$6,$7,$8,$9,$10,$11)`, movement.ID, movement.AccountID, movement.SessionID, disbursementID, movement.Direction, movement.AmountRp, movement.Kind, movement.Reason, movement.RecordedBy, movement.Role, movement.OccurredAt)
	return err
}

func (r *RefundRepository) SaveCompletedRefund(ctx context.Context, refund domain.Refund) error {
	_, err := r.transactions.Exec(ctx, `update refunds set status='done',version=version+1 where id=$1 and status='pending_return'`, refund.ID)
	return err
}

var _ application.RefundRepository = (*RefundRepository)(nil)
