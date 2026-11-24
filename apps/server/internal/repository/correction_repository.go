package repository

import (
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

// CorrectionRepository: order_corrections and the order updates a correction or a
// not-found decision makes. Every method runs in the caller's transaction.
type CorrectionRepository struct{ Orders *OrderRepository }

func NewCorrectionRepository(o *OrderRepository) *CorrectionRepository {
	return &CorrectionRepository{Orders: o}
}

// The expected version travels in the WHERE clause so two cashiers acting on the same
// order at once cannot both think they won.
func (r *CorrectionRepository) UpdatePaymentStatus(tx *gorm.DB, id string, status domain.PaymentStatus, accessUntil time.Time, version int64) (int64, error) {
	return r.bump(tx, id, version, "payment_status=?, access_until=?", string(status), accessUntil)
}

func (r *CorrectionRepository) CancelOrder(tx *gorm.DB, id, reason string, accessUntil time.Time, version int64) (int64, error) {
	return r.bump(tx, id, version, "order_status='cancelled', cancel_reason=?, access_until=?", reason, accessUntil)
}

// RaiseDue adds the price difference to the bill and reopens it as partial; the original
// payment stays, so paying the difference reuses the normal top-up path.
func (r *CorrectionRepository) RaiseDue(tx *gorm.DB, id string, amountRp, version int64) (int64, error) {
	return r.bump(tx, id, version, "total_rp=total_rp+?, remaining_due_rp=?, payment_status='partial'", amountRp, amountRp)
}

func (r *CorrectionRepository) bump(tx *gorm.DB, id string, version int64, set string, args ...any) (int64, error) {
	// set is a constant from this file, never user input.
	res := tx.Exec(`update orders set `+set+`, updated_at=now(), version=version+1 where id=? and version=?`, append(args, id, version)...)
	if res.Error != nil {
		return 0, res.Error
	}
	if res.RowsAffected == 0 {
		return 0, model.ErrInvalidCorrection
	}
	return version + 1, r.Orders.Publish(tx, id)
}

func (r *CorrectionRepository) RefundedTotal(tx *gorm.DB, orderID string) (total int64, err error) {
	err = tx.Raw(`select coalesce(sum(amount_rp),0) from refunds where order_id=?`, orderID).Row().Scan(&total) // Raw: aggregate
	return total, err
}

func (r *CorrectionRepository) SaveCorrection(tx *gorm.DB, c domain.Correction, refundID string) error {
	return tx.Exec(`insert into order_corrections(id,order_id,created_by,kind,reason,amount_rp,item_lines,refund_id,created_at)
		values(?,?,?,?,?,?,?,nullif(?,''),?)`, c.ID, c.OrderID, c.CreatedBy, c.Kind, c.Reason, c.AmountRp, c.ItemLines, refundID, c.CreatedAt).Error
}

func (r *CorrectionRepository) ForOrder(tx *gorm.DB, orderID string) ([]domain.Correction, error) {
	out := make([]domain.Correction, 0, 4)
	rows, err := tx.Raw(`select id,order_id,created_by,kind,reason,amount_rp,item_lines,created_at
		from order_corrections where order_id=? order by created_at, id`, orderID).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c domain.Correction
		if err := rows.Scan(&c.ID, &c.OrderID, &c.CreatedBy, &c.Kind, &c.Reason, &c.AmountRp, &c.ItemLines, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
