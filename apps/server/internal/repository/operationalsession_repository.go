package repository

import (
	"errors"
	"fmt"
	"time"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type OperationalSessionRepository struct {
	Repository[entity.OperationalSession]
}

func NewOperationalSessionRepository() *OperationalSessionRepository {
	return &OperationalSessionRepository{}
}

// FindOpen answers nil, nil when no shift is open.
func (r *OperationalSessionRepository) FindOpen(tx *gorm.DB) (*entity.OperationalSession, error) {
	var s entity.OperationalSession
	err := tx.Where("status <> ?", "closed").Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &s, err
}

// List returns shifts newest first from the keyset position `after`.
func (r *OperationalSessionRepository) LockPublication(tx *gorm.DB) error {
	// Raw: row lock on the single publication row serialises feed writers.
	return tx.Raw(`select position from publication_state where id=true for update`).Row().Scan(new(int64))
}

func (r *OperationalSessionRepository) LockByID(tx *gorm.DB, id string) (*entity.OperationalSession, error) {
	var s entity.OperationalSession
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &s, err
}

func (r *OperationalSessionRepository) CreateSession(tx *gorm.DB, s *entity.OperationalSession) error {
	return tx.Create(s).Error
}

func (r *OperationalSessionRepository) UpdateStatus(tx *gorm.DB, id, status string, version int64, at time.Time) (*entity.OperationalSession, error) {
	set := map[string]any{"status": status, "version": gorm.Expr("version + 1")}
	if status == "closed" {
		set["closed_at"] = at
	}
	q := tx.Model(&entity.OperationalSession{}).Where("id = ? and version = ?", id, version).Updates(set)
	if q.Error != nil {
		return nil, q.Error
	}
	if q.RowsAffected == 0 {
		return nil, model.ErrInvalidSession
	}
	return r.LockByID(tx, id)
}

func (r *OperationalSessionRepository) UnsettledCount(tx *gorm.DB, sessionID string) (int64, error) {
	var n int64
	err := tx.Table("orders").Where(`operational_session_id=? and (order_status in ('awaiting_verification','awaiting_kitchen') or (order_status='awaiting_payment' and (checkout_deadline_at is null or checkout_deadline_at>=now())) or (order_status in ('queued','reserve_paid') and payment_status='partial'))`, sessionID).Count(&n).Error
	return n, err
}

func (r *OperationalSessionRepository) HasFinalCount(tx *gorm.DB, sessionID, countID string) (bool, error) {
	var ok bool
	// Raw: join-existence check for the final count.
	err := tx.Raw(`select exists(select 1 from cash_counts c join operational_sessions s on s.id=c.operational_session_id where c.id=? and s.id=? and c.cash_account_id=s.cash_account_id)`, countID, sessionID).Row().Scan(&ok)
	return ok, err
}

func (r *OperationalSessionRepository) UntakenReserves(tx *gorm.DB, sessionID string) ([]entity.Order, error) {
	var rows []entity.Order
	err := tx.Where("operational_session_id=? and order_status='reserve_paid'", sessionID).Order("code").Find(&rows).Error
	return rows, err
}

func (r *OperationalSessionRepository) SaveOpeningMovement(tx *gorm.DB, id, accountID, sessionID, actorID, role string, amount int64, at time.Time) error {
	// Raw: ledger table has no GORM entity.
	return tx.Exec(`insert into cash_ledger_entries(id,cash_account_id,operational_session_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at) values(?,?,?,'in',?,'opening','modal awal',?,?,?)`, id, accountID, sessionID, amount, actorID, role, at).Error
}

func (r *OperationalSessionRepository) CancelUntakenReserve(tx *gorm.DB, o entity.Order, reason, refundID, actorID string, at time.Time) error {
	if reason == "" || actorID == "" {
		return model.ErrInvalidSession
	}
	if err := tx.Model(&entity.Order{}).Where("id=? and order_status='reserve_paid'", o.ID).Updates(map[string]any{"order_status": "cancelled", "cancel_reason": reason, "updated_at": at, "version": gorm.Expr("version+1")}).Error; err != nil {
		return err
	}
	// Raw: corrections table has no GORM entity.
	if err := tx.Exec(`insert into order_corrections(id,order_id,created_by,kind,reason,amount_rp,item_lines,created_at) values(?,?,?,'note',?,0,?,?)`, o.ID+"/untaken", o.ID, actorID, "reserve tidak diambil: "+reason, fmt.Sprintf(`{"forfeited_rp":0,"refunded_rp":%d}`, o.PaidRp), at).Error; err != nil {
		return err
	}
	if o.PaidRp > 0 && refundID != "" {
		// Raw: refunds table has no GORM entity; source payment via subselect.
		if err := tx.Exec(`insert into refunds(id,order_id,source_payment_id,status,reason,amount_rp,created_by,created_at,version) values(?,?,(select id from payments where order_id=? order by created_at desc limit 1),'pending_return',?,?,?,?,1)`, refundID, o.ID, o.ID, "reserve tidak diambil: "+reason, o.PaidRp, actorID, at).Error; err != nil {
			return err
		}
	}
	return NewOrderRepository().Publish(tx, o.ID)
}

func (r *OperationalSessionRepository) List(tx *gorm.DB, after *model.Cursor, limit int) ([]entity.OperationalSession, error) {
	q := tx.Model(&entity.OperationalSession{})
	if after != nil {
		// row-value comparison keeps the (opened_at, id) keyset on one index scan.
		q = q.Where("(opened_at, id) < (?, ?)", after.At, after.ID)
	}
	rows := make([]entity.OperationalSession, 0, limit)
	err := q.Order("opened_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
