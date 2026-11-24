package usecase

import (
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// RefundUseCase: T104 needs only to record a pending refund inside a payment transaction.
// T105 adds allocation, late payment and double payment on this type.
type RefundUseCase struct {
	RefundRepository *repository.RefundRepository
}

func NewRefundUseCase(r *repository.RefundRepository) *RefundUseCase {
	return &RefundUseCase{RefundRepository: r}
}

func (c *RefundUseCase) SaveRefund(tx *gorm.DB, f domain.Refund) error {
	return c.RefundRepository.SaveRefund(tx, f)
}
