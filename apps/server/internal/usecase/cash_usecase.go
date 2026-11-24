package usecase

import (
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// CashUseCase: T104 needs only the drawer-in movement of a cash payment. T105 adds
// the rest (manual movements, transfers, closing) on this type without changing this signature.
type CashUseCase struct {
	CashRepository *repository.CashRepository
}

func NewCashUseCase(r *repository.CashRepository) *CashUseCase {
	return &CashUseCase{CashRepository: r}
}

// RecordDrawerIn appends a cash payment to the drawer ledger inside the caller's transaction.
// The drawer row is locked first so two cashiers settling at once append in a defined order.
func (c *CashUseCase) RecordDrawerIn(tx *gorm.DB, movementID, sessionID, paymentID string, amountRp int64, actorID, actorRole string, at time.Time) (domain.CashMovement, error) {
	account, err := c.CashRepository.LockAccount(tx, "drawer")
	if err != nil {
		return domain.CashMovement{}, err
	}
	m := domain.CashMovement{
		ID: movementID, AccountID: account.ID, SessionID: sessionID, Direction: "in",
		AmountRp: amountRp, Kind: "payment_cash", RefID: paymentID,
		RecordedBy: actorID, Role: actorRole, OccurredAt: at, CreatedAt: at,
	}
	if err := c.CashRepository.SaveMovement(tx, m); err != nil {
		return domain.CashMovement{}, err
	}
	return m, nil
}
