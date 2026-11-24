package repository

import (
	"time"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
)

// RefundRepository: refund rows and their disbursements. Every method runs in the caller's transaction.
type RefundRepository struct{}

func NewRefundRepository() *RefundRepository { return &RefundRepository{} }

func (r *RefundRepository) SaveRefund(tx *gorm.DB, f entity.RefundView) error {
	return tx.Exec(`insert into refunds(id,order_id,source_payment_id,status,reason,amount_rp,created_by,created_at,version)
		values(?,?,nullif(?,''),?,?,?,?,now(),1)`, f.ID, f.OrderID, f.SourcePaymentID, f.Status, f.Reason, f.AmountRp, f.CreatedBy).Error
}

// LockRefund locks the refund row; an unknown id is an invalid completion, as before.
func (r *RefundRepository) LockRefund(tx *gorm.DB, id string) (*entity.RefundView, error) {
	f := &entity.RefundView{}
	rows, err := tx.Raw(`select id,order_id,coalesce(source_payment_id,''),amount_rp,reason,status,created_by from refunds where id=? for update`, id).Rows() // Raw: FOR UPDATE with coalesce
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, gorm.ErrRecordNotFound // old API answered 400 for an unknown refund
	}
	err = rows.Scan(&f.ID, &f.OrderID, &f.SourcePaymentID, &f.AmountRp, &f.Reason, &f.Status, &f.CreatedBy)
	return f, err
}

func (r *RefundRepository) UpdateRefund(tx *gorm.DB, f entity.RefundView) error {
	return tx.Exec(`update refunds set status=?,amount_rp=?,version=version+1 where id=?`, f.Status, f.AmountRp, f.ID).Error
}

func (r *RefundRepository) SaveDisbursement(tx *gorm.DB, d entity.RefundDisbursement) error {
	return tx.Exec(`insert into refund_disbursements(id,refund_id,method,amount_rp,actor_id,actor_role,reference,created_at)
		values(?,?,?,?,?,?,?,?)`, d.ID, d.RefundID, d.Method, d.AmountRp, d.ActorID, d.ActorRole, d.Reference, d.CreatedAt).Error
}

// MarkDone finishes a pending refund; the status guard keeps a second completion a no-op.
func (r *RefundRepository) MarkDone(tx *gorm.DB, id string) error {
	return tx.Exec(`update refunds set status='done',version=version+1 where id=? and status='pending_return'`, id).Error
}

// ForOrder reads refunds with who paid them out and how: that lives in refund_disbursements.
func (r *RefundRepository) ForOrder(tx *gorm.DB, orderID string) ([]entity.RefundView, error) {
	rows, err := tx.Raw(`select r.id,r.order_id,r.amount_rp,r.reason,r.status,r.created_by,
		coalesce(d.actor_id,''),d.created_at,coalesce(d.method,''),coalesce(d.reference,'')
		from refunds r left join refund_disbursements d on d.refund_id=r.id
		where r.order_id=? order by r.created_at, r.id`, orderID).Rows() // Raw: left join with nullable columns
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]entity.RefundView, 0, 4)
	for rows.Next() {
		var f entity.RefundView
		var doneAt *time.Time
		if err := rows.Scan(&f.ID, &f.OrderID, &f.AmountRp, &f.Reason, &f.Status, &f.CreatedBy, &f.DoneBy, &doneAt, &f.DoneMethod, &f.DoneRef); err != nil {
			return nil, err
		}
		if doneAt != nil {
			f.DoneAt, f.MarkedDone = *doneAt, true
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
