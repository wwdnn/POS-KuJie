package repository

import (
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PaymentRepository holds the order writes of the payment flows. Every method runs
// in the caller's transaction.
type PaymentRepository struct {
	Orders *OrderRepository
	Query  *OrderQueryRepository
}

func NewPaymentRepository() *PaymentRepository {
	return &PaymentRepository{Orders: NewOrderRepository(), Query: NewOrderQueryRepository()}
}

// LockOrder is SELECT ... FOR UPDATE on the order, with lines and options.
func (r *PaymentRepository) LockOrder(tx *gorm.DB, id string) (*domain.Order, error) {
	var e entity.Order
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&e).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, model.ErrOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	items, err := r.Query.Items(tx, []string{id})
	if err != nil {
		return nil, err
	}
	options, err := r.Query.Options(tx, []string{id})
	if err != nil {
		return nil, err
	}
	return converter.OrdersToDomain([]entity.Order{e}, items, options)[0], nil
}

func (r *PaymentRepository) ReferenceOwner(tx *gorm.DB, reference string) (string, error) {
	var ids []string
	err := tx.Table("payments").Where("provider_reference = ?", reference).Limit(1).Pluck("order_id", &ids).Error
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

// NextQueueNumber locks the shift row first, so two payments cannot draw one number.
func (r *PaymentRepository) NextQueueNumber(tx *gorm.DB, sessionID string) (int64, error) {
	var id string
	// Raw: row lock then max()+1 in one statement pair.
	if err := tx.Raw(`select id from operational_sessions where id=? for update`, sessionID).Row().Scan(&id); err != nil {
		return 0, err
	}
	var next int64
	err := tx.Raw(`select coalesce(max(queue_number),0)+1 from orders where operational_session_id=?`, sessionID).Row().Scan(&next)
	return next, err
}

func (r *PaymentRepository) SavePayment(tx *gorm.DB, p domain.Payment) error {
	err := tx.Exec(`insert into payments
		(id,order_id,method,status,amount_rp,cash_tendered_rp,cash_change_rp,receiving_account_key,provider_reference,claimed_at,verified_at,verified_by,created_at,version)
		values(?,?,?,'verified',?,?,?,?,nullif(?,''),?,?,?,now(),1)`,
		p.ID, p.OrderID, p.Method, p.AmountRp, p.CashTenderedRp, p.CashChangeRp,
		p.ReceivingAccountKey, p.ProviderReference, p.ReceivedAt, p.VerifiedAt, p.VerifiedByID).Error
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "payments_provider_reference_idx" {
		return model.ErrPaymentReferenceUsed // verifikasi bersamaan dengan referensi sama
	}
	return err
}

// SaveOrder writes the money/status columns and logs the change.
func (r *PaymentRepository) SaveOrder(tx *gorm.DB, o domain.Order) error {
	err := tx.Exec(`update orders set order_status=?,payment_status=?,paid_rp=?,remaining_due_rp=?,
		queue_number=nullif(?,0),access_until=?,updated_at=now(),version=? where id=?`,
		o.Status, o.Payment, o.PaidRp, o.RemainingDueRp, o.QueueNumber, o.AccessUntil, o.Version, o.ID).Error
	if err != nil {
		return err
	}
	return r.Orders.Publish(tx, o.ID)
}

// MarkAwaitingVerification and MarkExpired are version-guarded; a stale version is "not awaiting claim".
func (r *PaymentRepository) MarkAwaitingVerification(tx *gorm.DB, id string, version int64) (int64, error) {
	return r.bump(tx, id, version, "order_status='awaiting_verification'")
}

func (r *PaymentRepository) MarkExpired(tx *gorm.DB, id string, accessUntil time.Time, version int64) (int64, error) {
	return r.bump(tx, id, version, "order_status='expired', access_until=?", accessUntil)
}

func (r *PaymentRepository) bump(tx *gorm.DB, id string, version int64, set string, args ...any) (int64, error) {
	// set is a constant from this file, never user input.
	res := tx.Exec(`update orders set `+set+`, updated_at=now(), version=version+1 where id=? and version=?`, append(args, id, version)...)
	if res.Error != nil {
		return 0, res.Error
	}
	if res.RowsAffected == 0 {
		return 0, model.ErrNotAwaitingClaim
	}
	return version + 1, r.Orders.Publish(tx, id)
}

func (r *PaymentRepository) SaveWorkRequirements(tx *gorm.DB, reqs []domain.WorkRequirement) error {
	for _, q := range reqs {
		if err := tx.Exec(`insert into work_requirements(id,order_id,work_group_id,status,required_quantity,completed_quantity,delivered_quantity,version)
			values(?,?,?,?,?,?,?,?) on conflict (order_id,work_group_id) do nothing`,
			q.ID, q.OrderID, q.GroupID, q.Status, q.RequiredQuantity, q.CompletedQuantity, q.DeliveredQuantity, q.Version).Error; err != nil {
			return err
		}
		if err := r.PublishWork(tx, q.ID); err != nil {
			return err
		}
	}
	return nil
}

func (r *PaymentRepository) PublishWork(tx *gorm.DB, requirementID string) error {
	return tx.Exec(`with p as (update publication_state set position=position+1 where id=true returning position)
		insert into change_log(position,entity_type,entity_id,operation,payload)
		select p.position,'work',w.id,'work.progress',jsonb_build_object('order_id',w.order_id,'group_id',w.work_group_id,
			'status',w.status,'completed_quantity',w.completed_quantity,'delivered_quantity',w.delivered_quantity,'version',w.version)
		from p, work_requirements w where w.id=?`, requirementID).Error
}

// CompleteIfDelivered finishes a queued order whose kitchen work was done while a top-up was still owed (FR52).
func (r *PaymentRepository) CompleteIfDelivered(tx *gorm.DB, orderID string, at time.Time, accessUntil time.Time) (bool, error) {
	res := tx.Exec(`update orders set order_status='completed',updated_at=?,access_until=greatest(coalesce(access_until,?),?),version=version+1
		where id=? and order_status='queued' and payment_status='verified'
		and exists(select 1 from work_requirements where order_id=?)
		and not exists(select 1 from work_requirements where order_id=? and delivered_quantity<required_quantity)`,
		at, accessUntil, accessUntil, orderID, orderID, orderID)
	if res.Error != nil || res.RowsAffected == 0 {
		return false, res.Error
	}
	return true, r.Orders.Publish(tx, orderID)
}
