package repository

import (
	"github.com/thekujie/server/internal/domain"
	"gorm.io/gorm"
)

// RefundRepository: T104 needs only SaveRefund (overpayment). T105 adds the rest on this type.
type RefundRepository struct{}

func NewRefundRepository() *RefundRepository { return &RefundRepository{} }

func (r *RefundRepository) SaveRefund(tx *gorm.DB, f domain.Refund) error {
	return tx.Exec(`insert into refunds(id,order_id,source_payment_id,status,reason,amount_rp,created_by,created_at,version)
		values(?,?,nullif(?,''),?,?,?,?,now(),1)`, f.ID, f.OrderID, f.SourcePaymentID, f.Status, f.Reason, f.AmountRp, f.CreatedBy).Error
}
