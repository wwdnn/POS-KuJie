package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type PaymentRepository struct {
	transactions *TransactionRunner
}

func NewPaymentRepository(transactions *TransactionRunner) *PaymentRepository {
	return &PaymentRepository{transactions: transactions}
}

func (r *PaymentRepository) LockOrder(ctx context.Context, orderID string) (*domain.Order, error) {
	var order domain.Order
	var queueNumber *int64
	var accessUntil *time.Time
	var rounding domain.RoundInfo
	var checkoutStart, checkoutDeadline *time.Time
	err := r.transactions.QueryRow(ctx, `select id,code,coalesce(operational_session_id,''),coalesce(customer_session_id,''),
		service_type,order_status,payment_status,total_rp,paid_rp,remaining_due_rp,queue_number,access_until,version,
		source,rounding_mode,rounding_multiple_rp,rounding_before_rp,rounding_delta_rp,rounding_revision,
		checkout_started_at,checkout_deadline_at
		from orders where id=$1 for update`, orderID).Scan(
		&order.ID, &order.Code, &order.OperationalSessionID, &order.CustomerSessionID,
		&order.ServiceType, &order.Status, &order.Payment, &order.TotalRp, &order.PaidRp,
		&order.RemainingDueRp, &queueNumber, &accessUntil, &order.Version,
		&order.Source, &rounding.Mode, &rounding.MultipleRp, &rounding.BeforeRp, &rounding.DeltaRp, &rounding.Revision,
		&checkoutStart, &checkoutDeadline,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	if rounding.Revision > 0 {
		rounding.AfterRp = order.TotalRp
		order.CashRounding = &rounding
	}
	if checkoutDeadline != nil {
		order.Checkout = domain.Checkout{Activated: true, DeadlineAt: *checkoutDeadline}
		if checkoutStart != nil {
			order.Checkout.StartedAt = *checkoutStart
		}
	}
	if queueNumber != nil {
		order.QueueNumber = *queueNumber
	}
	if accessUntil != nil {
		order.AccessUntil = *accessUntil
	}
	rows, err := r.transactions.Query(ctx, `select id,coalesce(menu_id,''),work_group_id,menu_name_snapshot,quantity,unit_price_rp,total_rp,notes from order_items where order_id=$1 order by id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item domain.OrderItem
		if err := rows.Scan(&item.ItemID, &item.MenuID, &item.WorkGroupID, &item.Name, &item.Quantity, &item.UnitPriceRp, &item.LineTotalRp, &item.Notes); err != nil {
			return nil, err
		}
		item.Options = []domain.OrderOption{}
		order.Items = append(order.Items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if err := loadItemOptions(ctx, r.transactions, []*domain.Order{&order}); err != nil {
		return nil, err
	}
	return &order, nil
}

func (r *PaymentRepository) ReferenceOwner(ctx context.Context, reference string) (string, error) {
	var orderID string
	err := r.transactions.QueryRow(ctx, `select order_id from payments where provider_reference=$1 limit 1`, reference).Scan(&orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return orderID, err
}

func (r *PaymentRepository) NextQueueNumber(ctx context.Context, sessionID string) (int64, error) {
	var ignored string
	if err := r.transactions.QueryRow(ctx, `select id from operational_sessions where id=$1 for update`, sessionID).Scan(&ignored); err != nil {
		return 0, err
	}
	var next int64
	err := r.transactions.QueryRow(ctx, `select coalesce(max(queue_number),0)+1 from orders where operational_session_id=$1`, sessionID).Scan(&next)
	return next, err
}

func (r *PaymentRepository) SavePayment(ctx context.Context, payment domain.Payment) error {
	_, err := r.transactions.Exec(ctx, `insert into payments
		(id,order_id,method,status,amount_rp,cash_tendered_rp,cash_change_rp,receiving_account_key,provider_reference,claimed_at,verified_at,verified_by,created_at,version)
		values($1,$2,$3,'verified',$4,$5,$6,$7,nullif($8,''),$9,$10,$11,now(),1)`,
		payment.ID, payment.OrderID, payment.Method, payment.AmountRp, payment.CashTenderedRp, payment.CashChangeRp,
		payment.ReceivingAccountKey, payment.ProviderReference, payment.ReceivedAt, payment.VerifiedAt, payment.VerifiedByID)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "payments_provider_reference_idx" {
		return application.ErrPaymentReferenceUsed // verifikasi bersamaan dengan referensi sama
	}
	return err
}

func (r *PaymentRepository) SaveRefund(ctx context.Context, refund domain.Refund) error {
	_, err := r.transactions.Exec(ctx, `insert into refunds(id,order_id,source_payment_id,status,reason,amount_rp,created_by,created_at,version)
		values($1,$2,nullif($3,''),$4,$5,$6,$7,now(),1)`, refund.ID, refund.OrderID, refund.SourcePaymentID, refund.Status, refund.Reason, refund.AmountRp, refund.CreatedBy)
	return err
}

func (r *PaymentRepository) LockRefund(ctx context.Context, id string) (*domain.Refund, error) {
	refund := &domain.Refund{}
	err := r.transactions.QueryRow(ctx, `select id,order_id,coalesce(source_payment_id,''),amount_rp,reason,status,created_by from refunds where id=$1 for update`, id).Scan(
		&refund.ID, &refund.OrderID, &refund.SourcePaymentID, &refund.AmountRp, &refund.Reason, &refund.Status, &refund.CreatedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrInvalidRefund
	}
	return refund, err
}

// CompleteIfDelivered finishes a queued order whose kitchen work was done while a top-up was still owed (FR52).
func (r *PaymentRepository) CompleteIfDelivered(ctx context.Context, orderID string, at time.Time) (bool, error) {
	tag, err := r.transactions.Exec(ctx, `update orders set order_status='completed',updated_at=$2,access_until=greatest(coalesce(access_until,$3),$3),version=version+1
		where id=$1 and order_status='queued' and payment_status='verified'
		and exists(select 1 from work_requirements where order_id=$1)
		and not exists(select 1 from work_requirements where order_id=$1 and delivered_quantity<required_quantity)`, orderID, at, at.Add(application.AccessDuration))
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	return true, r.transactions.publishOrder(ctx, orderID)
}

func (r *PaymentRepository) UpdateRefund(ctx context.Context, refund domain.Refund) error {
	_, err := r.transactions.Exec(ctx, `update refunds set status=$2,amount_rp=$3,version=version+1 where id=$1`, refund.ID, refund.Status, refund.AmountRp)
	return err
}

func (r *PaymentRepository) SaveWorkRequirements(ctx context.Context, requirements []domain.WorkRequirement) error {
	for _, requirement := range requirements {
		if _, err := r.transactions.Exec(ctx, `insert into work_requirements(id,order_id,work_group_id,status,required_quantity,completed_quantity,delivered_quantity,version)
			values($1,$2,$3,$4,$5,$6,$7,$8) on conflict (order_id,work_group_id) do nothing`,
			requirement.ID, requirement.OrderID, requirement.GroupID, requirement.Status, requirement.RequiredQuantity,
			requirement.CompletedQuantity, requirement.DeliveredQuantity, requirement.Version); err != nil {
			return err
		}
		if err := r.transactions.publishWork(ctx, requirement.ID); err != nil {
			return err
		}
	}
	return nil
}

func (r *PaymentRepository) SaveOrder(ctx context.Context, order domain.Order) error {
	_, err := r.transactions.Exec(ctx, `update orders set order_status=$2,payment_status=$3,paid_rp=$4,remaining_due_rp=$5,
		queue_number=nullif($6,0),access_until=$7,updated_at=now(),version=$8 where id=$1`,
		order.ID, order.Status, order.Payment, order.PaidRp, order.RemainingDueRp, order.QueueNumber, order.AccessUntil, order.Version)
	if err != nil {
		return err
	}
	return r.transactions.publishOrder(ctx, order.ID)
}

var _ application.PaymentRepository = (*PaymentRepository)(nil)
