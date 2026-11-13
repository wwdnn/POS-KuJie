package postgres

import (
	"context"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type ReserveRepository struct {
	transactions *TransactionRunner
	payments     *PaymentRepository
	queries      *QueryRepository
}

func NewReserveRepository(t *TransactionRunner) *ReserveRepository {
	return &ReserveRepository{transactions: t, payments: NewPaymentRepository(t), queries: NewQueryRepository(t)}
}

func (r *ReserveRepository) LockOrder(ctx context.Context, id string) (*domain.Order, error) {
	return r.payments.LockOrder(ctx, id)
}

func (r *ReserveRepository) SaveDecision(ctx context.Context, o domain.Order, removed []domain.OrderItem, actorID string, at time.Time) error {
	for _, item := range removed {
		if _, err := r.transactions.Exec(ctx, `insert into reserve_unavailable_items(item_id,order_id,menu_name_snapshot,quantity,total_rp,decided_by,decided_at)
			values($1,$2,$3,$4,$5,$6,$7)`, item.ItemID, o.ID, item.Name, item.Quantity, item.LineTotalRp, actorID, at); err != nil {
			return err
		}
		if _, err := r.transactions.Exec(ctx, `delete from order_item_options where order_item_id=$1`, item.ItemID); err != nil {
			return err
		}
		if _, err := r.transactions.Exec(ctx, `delete from order_items where id=$1`, item.ItemID); err != nil {
			return err
		}
	}
	var started, deadline *time.Time
	if o.Checkout.Activated {
		started, deadline = &o.Checkout.StartedAt, &o.Checkout.DeadlineAt
	}
	if _, err := r.transactions.Exec(ctx, `update orders set order_status=$2,subtotal_rp=$3,total_rp=$3,remaining_due_rp=$3,
		checkout_started_at=$4,checkout_deadline_at=$5,cancel_reason=$6,updated_at=now(),version=$7 where id=$1`,
		o.ID, o.Status, o.TotalRp, started, deadline, o.CancelReason, o.Version); err != nil {
		return err
	}
	return r.transactions.publishOrder(ctx, o.ID)
}

// PaidUnreleased reads the partial index orders_reserve_paid_created_idx in
// (created_at, id) order: a deep page costs the same as the first.
func (r *ReserveRepository) PaidUnreleased(ctx context.Context, search string, after *application.Cursor, limit int) ([]*domain.Order, error) {
	q := `select ` + orderColumns + ` from orders where order_status='reserve_paid' and ($1='' or code ilike $1||'%')`
	args := []any{search, limit}
	if after != nil {
		q += ` and (created_at > $3 or (created_at = $3 and id > $4))`
		args = append(args, after.At, after.ID)
	}
	return r.queries.scanOrders(ctx, q+` order by created_at, id limit $2`, args...)
}

var _ application.ReserveRepository = (*ReserveRepository)(nil)
