package repository

import (
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"gorm.io/gorm"
)

type ReserveRepository struct {
	Payments *PaymentRepository
	Query    *OrderQueryRepository
}

func NewReserveRepository(p *PaymentRepository, q *OrderQueryRepository) *ReserveRepository {
	return &ReserveRepository{Payments: p, Query: q}
}

func (r *ReserveRepository) SaveDecision(tx *gorm.DB, o domain.Order, removed []domain.OrderItem, actor string, at time.Time) error {
	for _, item := range removed {
		// Raw: insert-select snapshots the line before it is deleted.
		if err := tx.Exec(`insert into reserve_unavailable_items(item_id,order_id,menu_name_snapshot,quantity,total_rp,decided_by,decided_at) values(?,?,?,?,?,?,?)`, item.ItemID, o.ID, item.Name, item.Quantity, item.LineTotalRp, actor, at).Error; err != nil {
			return err
		}
		// Raw: delete by child key; GORM needs a model for no gain.
		if err := tx.Exec(`delete from order_item_options where order_item_id=?`, item.ItemID).Error; err != nil {
			return err
		}
		// Raw: delete by key; line was snapshotted above.
		if err := tx.Exec(`delete from order_items where id=?`, item.ItemID).Error; err != nil {
			return err
		}
	}
	var started, deadline *time.Time
	if o.Checkout.Activated {
		started, deadline = &o.Checkout.StartedAt, &o.Checkout.DeadlineAt
	}
	// Raw: one multi-column update with computed totals.
	if err := tx.Exec(`update orders set order_status=?,subtotal_rp=?,total_rp=?,remaining_due_rp=?,checkout_started_at=?,checkout_deadline_at=?,cancel_reason=?,updated_at=now(),version=? where id=?`, o.Status, o.TotalRp, o.TotalRp, o.TotalRp, started, deadline, o.CancelReason, o.Version, o.ID).Error; err != nil {
		return err
	}
	return NewOrderRepository().Publish(tx, o.ID)
}

func (r *ReserveRepository) PaidUnreleased(tx *gorm.DB, search string, after *model.Cursor, limit int) ([]*domain.Order, error) {
	q := tx.Where("order_status='reserve_paid'")
	if search != "" {
		q = q.Where("code ilike ?", search+"%")
	}
	if after != nil {
		q = q.Where("(created_at,id) > (?,?)", after.At, after.ID)
	}
	var rows []entity.Order
	if err := q.Order("created_at,id").Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []*domain.Order{}, nil
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	items, err := r.Query.Items(tx, ids)
	if err != nil {
		return nil, err
	}
	options, err := r.Query.Options(tx, ids)
	if err != nil {
		return nil, err
	}
	return converter.OrdersToDomain(rows, items, options), nil
}
