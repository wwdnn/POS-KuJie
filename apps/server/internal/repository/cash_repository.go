package repository

import (
	"github.com/thekujie/server/internal/domain"
	"gorm.io/gorm"
)

// CashRepository: T104 needs the drawer lock and ledger append; T105 adds the rest on this type.
type CashRepository struct{}

func NewCashRepository() *CashRepository { return &CashRepository{} }

// LockAccount locks the account row and reads its balance.
func (r *CashRepository) LockAccount(tx *gorm.DB, id string) (*domain.CashAccount, error) {
	a := &domain.CashAccount{ID: id}
	if err := tx.Raw(`select name,version from cash_accounts where id=? and active=true for update`, id).Row().Scan(&a.Name, &a.Version); err != nil {
		return a, err
	}
	err := tx.Raw(`select coalesce(sum(case when direction='in' then amount_rp when direction='out' then -amount_rp else amount_rp end),0) from cash_ledger_entries where cash_account_id=?`, id).Row().Scan(&a.BalanceRp)
	return a, err
}

// SaveMovement routes RefID to the matching column so each UNIQUE constraint keeps its meaning:
// one payment moves the drawer once, likewise one refund disbursement.
func (r *CashRepository) SaveMovement(tx *gorm.DB, m domain.CashMovement) error {
	paymentID, refundID, transferID := "", "", ""
	switch m.Kind {
	case "payment_cash":
		paymentID = m.RefID
	case "refund_cash":
		refundID = m.RefID
	case "transfer":
		transferID = m.RefID
	}
	return tx.Exec(`insert into cash_ledger_entries
		(id,cash_account_id,operational_session_id,payment_id,refund_disbursement_id,transfer_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at)
		values(?,?,nullif(?,''),nullif(?,''),nullif(?,''),nullif(?,''),?,?,?,?,?,?,?)`,
		m.ID, m.AccountID, m.SessionID, paymentID, refundID, transferID,
		m.Direction, m.AmountRp, m.Kind, m.Reason, m.RecordedBy, m.Role, m.OccurredAt).Error
}
