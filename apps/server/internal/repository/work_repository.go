package repository

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// WorkRepository holds the kitchen-side writes: fulfillment records, requirements,
// dispatches and emergency notes. Every method runs in the caller's transaction.
type WorkRepository struct {
	Orders   *OrderRepository
	Payments *PaymentRepository // PublishWork
}

func NewWorkRepository(o *OrderRepository, p *PaymentRepository) *WorkRepository {
	return &WorkRepository{Orders: o, Payments: p}
}

// LockQueuedOrder locks the order row only while it is queued. A missing or non-queued
// order is a rejection (as before: a plain "no rows" that sync reports as rejected).
func (r *WorkRepository) LockQueuedOrder(tx *gorm.DB, orderID string) error {
	var e entity.Order
	err := tx.Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND order_status = 'queued'", orderID).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.ErrInvalidAction
	}
	return err
}

// LockRequirement: requirements only exist once payment queued the order.
func (r *WorkRepository) LockRequirement(tx *gorm.DB, orderID, groupID string) (*entity.WorkRequirementView, error) {
	var e entity.WorkRequirement
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("order_id = ? AND work_group_id = ?", orderID, groupID).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, model.ErrNotQueued
	}
	if err != nil {
		return nil, err
	}
	return &entity.WorkRequirementView{ID: e.ID, OrderID: e.OrderID, GroupID: e.WorkGroupID, Status: e.Status,
		RequiredQuantity: e.RequiredQuantity, CompletedQuantity: e.CompletedQuantity, DeliveredQuantity: e.DeliveredQuantity, Version: e.Version}, nil
}

func (r *WorkRepository) SaveRecord(tx *gorm.DB, rec entity.FulfillmentRecordView) error {
	return tx.Create(&entity.FulfillmentRecord{ID: rec.ID, WorkRequirementID: rec.RequirementID, Kind: rec.Kind,
		Quantity: rec.Quantity, ActorID: rec.ActorID, CreatedAt: rec.CreatedAt}).Error
}

// SaveRequirement writes the progress columns and logs the change.
func (r *WorkRepository) SaveRequirement(tx *gorm.DB, q entity.WorkRequirementView) error {
	err := tx.Model(&entity.WorkRequirement{}).Where("id = ?", q.ID).Updates(map[string]any{
		"status": q.Status, "completed_quantity": q.CompletedQuantity, "delivered_quantity": q.DeliveredQuantity, "version": q.Version}).Error
	if err != nil {
		return err
	}
	return r.Payments.PublishWork(tx, q.ID)
}

// AllRequirementsDelivered: an unsettled correction top-up holds completion (FR52);
// PaymentRepository.CompleteIfDelivered finishes the order once it is paid.
func (r *WorkRepository) AllRequirementsDelivered(tx *gorm.DB, orderID string) (bool, error) {
	var pending int64
	if err := tx.Model(&entity.WorkRequirement{}).Where("order_id = ? AND delivered_quantity < required_quantity", orderID).Count(&pending).Error; err != nil || pending > 0 {
		return false, err
	}
	var settled int64
	err := tx.Model(&entity.Order{}).Where("id = ? AND payment_status = 'verified'", orderID).Count(&settled).Error
	return settled > 0, err
}

// CompleteOrder: queued+verified -> completed, access window counts from completion.
func (r *WorkRepository) CompleteOrder(tx *gorm.DB, orderID string, at time.Time, accessUntil time.Time) (entity.OrderView, error) {
	res := tx.Model(&entity.Order{}).Where("id = ? AND order_status = 'queued' AND payment_status = 'verified'", orderID).Updates(map[string]any{
		"order_status": "completed", "updated_at": at,
		"access_until": gorm.Expr("greatest(coalesce(access_until, ?), ?)", accessUntil, accessUntil),
		"version":      gorm.Expr("version + 1")})
	if res.Error != nil {
		return entity.OrderView{}, res.Error
	}
	if res.RowsAffected == 0 {
		return entity.OrderView{}, model.ErrInvalidAction
	}
	var e entity.Order
	if err := tx.Select("id", "code", "order_status", "payment_status", "version").Where("id = ?", orderID).Take(&e).Error; err != nil {
		return entity.OrderView{}, err
	}
	return entity.OrderView{ID: e.ID, Code: e.Code, Status: entity.OrderStatus(e.OrderStatus), Payment: entity.PaymentStatus(e.PaymentStatus), Version: e.Version},
		r.Orders.Publish(tx, orderID)
}

// LockOrderStatus holds the order row so its status cannot change between the check and
// the dispatch insert.
func (r *WorkRepository) LockOrderStatus(tx *gorm.DB, orderID string) (string, error) {
	var e entity.Order
	err := tx.Select("order_status").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", orderID).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", model.ErrOrderNotFound
	}
	return e.OrderStatus, err
}

func (r *WorkRepository) RequirementExists(tx *gorm.DB, orderID, groupID string) (bool, error) {
	var n int64
	err := tx.Model(&entity.WorkRequirement{}).Where("order_id = ? AND work_group_id = ?", orderID, groupID).Count(&n).Error
	return n > 0, err
}

func (r *WorkRepository) SaveDispatch(tx *gorm.DB, d entity.WorkDispatchView) error {
	return tx.Create(&entity.WorkDispatch{ID: d.ID, OrderID: d.OrderID, WorkGroupID: d.GroupID, Method: d.Method,
		ActorID: d.ActorID, DispatchedAt: d.DispatchedAt}).Error
}

// ExistingNote locks and returns a stored note, nil when absent.
func (r *WorkRepository) ExistingNote(tx *gorm.DB, noteID string) (*entity.EmergencyNoteView, error) {
	var e entity.EmergencyNote
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", noteID).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	n := &entity.EmergencyNoteView{ID: e.ID, OrderCode: e.OriginalOrderCode, Items: e.Items, CreatedBy: e.CreatedBy, CreatedAt: e.CreatedAt}
	if e.MatchOrderID != nil {
		n.MatchOrderID = *e.MatchOrderID
	}
	if e.OperationalSessionID != nil {
		n.SessionID = *e.OperationalSessionID
	}
	return n, nil
}

// SaveNote: the session defaults to the open one. Raw: nullif + subselect default in one insert.
func (r *WorkRepository) SaveNote(tx *gorm.DB, n entity.EmergencyNoteView) error {
	err := tx.Exec(`insert into emergency_notes(id,original_order_code,match_order_id,items,created_by,operational_session_id,created_at)
		values(?,?,nullif(?,''),?,?,coalesce(nullif(?,''),(select id from operational_sessions where status<>'closed' order by opened_at desc limit 1)),?)`,
		n.ID, n.OrderCode, n.MatchOrderID, n.Items, n.CreatedBy, n.SessionID, n.CreatedAt).Error
	var pg *pgconn.PgError
	if errors.Is(err, gorm.ErrDuplicatedKey) || errors.As(err, &pg) && pg.Code == "23505" { // emergency_notes_paper_number_uq
		return model.ErrPaperNumberUsed
	}
	return err
}
