package repository

import (
	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SessionReportRepository: reads behind the shift history screen and the export. All in the caller's transaction.
type SessionReportRepository struct{}

func NewSessionReportRepository() *SessionReportRepository { return &SessionReportRepository{} }

// Session reads one shift (open or closed). It keeps the row lock of the old SessionByID.
func (r *SessionReportRepository) Session(tx *gorm.DB, id string) (*entity.OperationalSession, error) {
	var s entity.OperationalSession
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&s).Error
	return &s, err
}

// Payments lists the verified payments of a shift's orders, oldest first.
func (r *SessionReportRepository) Payments(tx *gorm.DB, sessionID string) ([]entity.SessionPaymentRow, error) {
	rows := make([]entity.SessionPaymentRow, 0, 8)
	err := tx.Table("payments p").
		Select(`p.id, p.order_id, p.method, p.amount_rp, p.cash_tendered_rp, p.cash_change_rp,
			coalesce(p.provider_reference,'') as provider_reference, coalesce(p.receiving_account_key,'') as receiving_account_key,
			coalesce(p.claimed_at,p.created_at) as received_at, coalesce(p.verified_by,'') as verified_by,
			coalesce(p.verified_at,p.created_at) as verified_at`).
		Joins("join orders o on o.id = p.order_id").
		Where("o.operational_session_id = ? and p.status = ?", sessionID, "verified").
		Order("p.created_at, p.id").Scan(&rows).Error
	return rows, err
}

// Refunds lists the refunds of a shift's orders with who paid them out; the promise lives in refunds, the payout in refund_disbursements.
func (r *SessionReportRepository) Refunds(tx *gorm.DB, sessionID string) ([]entity.SessionRefundRow, error) {
	rows := make([]entity.SessionRefundRow, 0, 4)
	err := tx.Table("refunds r").
		Select(`r.id, r.order_id, r.amount_rp, r.reason, r.status, r.created_by,
			coalesce(d.actor_id,'') as done_by, d.created_at as done_at, coalesce(d.method,'') as done_method, coalesce(d.reference,'') as done_ref`).
		Joins("left join refund_disbursements d on d.refund_id = r.id").
		Joins("join orders o on o.id = r.order_id").
		Where("o.operational_session_id = ?", sessionID).
		Order("r.created_at, r.id").Scan(&rows).Error
	return rows, err
}

// EnqueueExport is idempotent by job id: asking twice queues once.
func (r *SessionReportRepository) EnqueueExport(tx *gorm.DB, job *entity.OutboxJob) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(job).Error
}
