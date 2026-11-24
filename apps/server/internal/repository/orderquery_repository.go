package repository

import (
	"errors"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

// OrderQueryRepository is the read side: no locks, no writes.
type OrderQueryRepository struct{}

func NewOrderQueryRepository() *OrderQueryRepository { return &OrderQueryRepository{} }

// ErrOrderNotFound is the one not-found answer of this repository.
var ErrOrderNotFound = errors.New("order not found")

func (r *OrderQueryRepository) one(tx *gorm.DB, where string, arg any) (*entity.Order, error) {
	var o entity.Order
	err := tx.Where(where, arg).Take(&o).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrOrderNotFound
	}
	return &o, err
}

func (r *OrderQueryRepository) Order(tx *gorm.DB, id string) (*entity.Order, error) {
	return r.one(tx, "id = ?", id)
}

func (r *OrderQueryRepository) OrderByCode(tx *gorm.DB, code string) (*entity.Order, error) {
	return r.one(tx, "code = ?", code)
}

// ByStatus: queued work is served oldest first; orders without a queue number
// (not yet paid) sort last so the kitchen never starts on unpaid food.
func (r *OrderQueryRepository) ByStatus(tx *gorm.DB, status string) ([]entity.Order, error) {
	out := []entity.Order{}
	err := tx.Where("order_status = ?", status).Order("queue_number ASC NULLS LAST, code").Find(&out).Error
	return out, err
}

// ByCustomerSession pages newest first on (created_at, id), the order of orders_customer_idx.
func (r *OrderQueryRepository) ByCustomerSession(tx *gorm.DB, customerSessionID string, after *model.Cursor, limit int) ([]entity.Order, error) {
	q := tx.Where("customer_session_id = ?", customerSessionID)
	if after != nil {
		q = q.Where("(created_at < ? OR (created_at = ? AND id > ?))", after.At, after.At, after.ID)
	}
	out := []entity.Order{}
	err := q.Order("created_at DESC, id").Limit(limit).Find(&out).Error
	return out, err
}

// Items and Options load every line of all the orders in two queries, not two per order.
func (r *OrderQueryRepository) Items(tx *gorm.DB, orderIDs []string) ([]entity.OrderItem, error) {
	out := []entity.OrderItem{}
	if len(orderIDs) == 0 {
		return out, nil
	}
	err := tx.Where("order_id IN ?", orderIDs).Order("order_id, id").Find(&out).Error
	return out, err
}

func (r *OrderQueryRepository) Options(tx *gorm.DB, orderIDs []string) ([]entity.OrderItemOptionRow, error) {
	out := []entity.OrderItemOptionRow{}
	if len(orderIDs) == 0 {
		return out, nil
	}
	err := tx.Table("order_item_options x").
		Select("x.order_item_id AS order_item_id, coalesce(o.group_id,'') AS group_id, x.group_name_snapshot AS group_name_snapshot, coalesce(x.option_id,'') AS option_id, x.option_name_snapshot AS option_name_snapshot, x.price_delta_rp AS price_delta_rp").
		Joins("JOIN order_items i ON i.id = x.order_item_id").
		Joins("LEFT JOIN menu_options o ON o.id = x.option_id").
		Where("i.order_id IN ?", orderIDs).Order("x.order_item_id, x.option_name_snapshot").Scan(&out).Error
	return out, err
}

func (r *OrderQueryRepository) VerifiedPayments(tx *gorm.DB, orderID string) ([]entity.Payment, error) {
	out := []entity.Payment{}
	err := tx.Where("order_id = ? AND status = ?", orderID, "verified").Order("created_at, id").Find(&out).Error
	return out, err
}

func (r *OrderQueryRepository) Refunds(tx *gorm.DB, orderID string) ([]entity.Refund, error) {
	out := []entity.Refund{}
	err := tx.Where("order_id = ?", orderID).Order("created_at, id").Find(&out).Error
	return out, err
}

func (r *OrderQueryRepository) RemovedItems(tx *gorm.DB, orderID string) ([]entity.RemovedItem, error) {
	out := []entity.RemovedItem{}
	err := tx.Where("order_id = ?", orderID).Order("item_id").Find(&out).Error
	return out, err
}

func (r *OrderQueryRepository) Requirements(tx *gorm.DB, orderID string) ([]entity.WorkRequirement, error) {
	out := []entity.WorkRequirement{}
	err := tx.Where("order_id = ?", orderID).Order("work_group_id").Find(&out).Error
	return out, err
}

// Transactions pages paid orders on (created_at desc, id). Search is a position()
// test, not LIKE, so a typed % or _ stays literal.
// ponytail: scans orders by created_at; add a partial index on paid orders if one venue's table ever makes this slow.
func (r *OrderQueryRepository) Transactions(tx *gorm.DB, filter model.TransactionFilter, after *model.Cursor, limit int) ([]entity.TransactionRow, error) {
	q := tx.Table("orders o").Select(`o.id AS order_id, o.code AS code, coalesce(o.table_name_snapshot,'') AS table_name, o.customer_label AS customer_label,
		coalesce(o.queue_number,0) AS queue_number, o.service_type AS service_type, o.order_status AS order_status,
		coalesce((select p.method from payments p where p.order_id=o.id and p.status='verified' order by p.created_at,p.id limit 1),'') AS method,
		o.total_rp AS total_rp,
		coalesce((select sum(f.amount_rp) from refunds f where f.order_id=o.id and f.status='pending_return'),0) AS refund_pending_rp,
		coalesce((select sum(f.amount_rp) from refunds f where f.order_id=o.id and f.status in ('done','allocated')),0) AS refund_done_rp,
		o.created_at AS created_at`).Where("o.paid_rp > 0")
	if filter.Search != "" {
		q = q.Where("position(lower(?) in lower(concat_ws(' ',o.code,o.table_name_snapshot,o.customer_label,'A-'||lpad(coalesce(o.queue_number,0)::text,2,'0')))) > 0", filter.Search)
	}
	if filter.RefundPending {
		q = q.Where("exists(select 1 from refunds f where f.order_id=o.id and f.status='pending_return')")
	}
	if after != nil {
		q = q.Where("(o.created_at < ? OR (o.created_at = ? AND o.id > ?))", after.At, after.At, after.ID)
	}
	out := []entity.TransactionRow{}
	err := q.Order("o.created_at DESC, o.id").Limit(limit).Scan(&out).Error
	return out, err
}

// PaperNumberUsed reports whether the code is taken in the open shift (same key as the unique index).
func (r *OrderQueryRepository) PaperNumberUsed(tx *gorm.DB, code string) (bool, error) {
	var ids []string
	err := tx.Table("emergency_notes e").
		Where("upper(btrim(e.original_order_code)) = upper(btrim(?))", code).
		Where("coalesce(e.operational_session_id,'') = coalesce((select id from operational_sessions where status<>'closed' order by opened_at desc limit 1),'')").
		Limit(1).Pluck("e.id", &ids).Error
	return len(ids) > 0, err
}

// Unsettled lists what still blocks closing: orders whose money has not settled.
func (r *OrderQueryRepository) Unsettled(tx *gorm.DB, sessionID string) ([]entity.Order, error) {
	out := []entity.Order{}
	err := tx.Where(`operational_session_id = ? and (order_status in ('awaiting_verification','awaiting_kitchen')
		or (order_status='awaiting_payment' and (checkout_deadline_at is null or checkout_deadline_at>=now()))
		or (order_status in ('queued','reserve_paid') and payment_status='partial'))`, sessionID).Order("code").Find(&out).Error
	return out, err
}

// UntakenReserves lists paid reserves that closing must decide on.
func (r *OrderQueryRepository) UntakenReserves(tx *gorm.DB, sessionID string) ([]entity.Order, error) {
	out := []entity.Order{}
	err := tx.Where("operational_session_id = ? and order_status='reserve_paid'", sessionID).Order("code").Find(&out).Error
	return out, err
}
