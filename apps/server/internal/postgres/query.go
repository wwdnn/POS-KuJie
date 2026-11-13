package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type QueryRepository struct {
	transactions *TransactionRunner
}

func NewQueryRepository(transactions *TransactionRunner) *QueryRepository {
	return &QueryRepository{transactions: transactions}
}

const orderColumns = `id,code,coalesce(operational_session_id,''),coalesce(customer_session_id,''),
	coalesce(table_id,''),coalesce(table_name_snapshot,''),service_type,order_status,payment_status,
	takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,queue_number,access_until,version,
	source,rounding_mode,rounding_multiple_rp,rounding_before_rp,rounding_delta_rp,rounding_revision,created_at,
	checkout_started_at,checkout_deadline_at,coalesce(cancel_reason,''),customer_label`

// scanOrders reads a whole result set of orders, then fills all their items
// and options in two more queries (not two per order): the queue and the
// closing check list hundreds of orders at once.
func (r *QueryRepository) scanOrders(ctx context.Context, sql string, args ...any) ([]*domain.Order, error) {
	rows, err := r.transactions.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	orders := make([]*domain.Order, 0, 8)
	for rows.Next() {
		order, err := scanOrderRow(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		orders = append(orders, order)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := r.loadItems(ctx, orders); err != nil {
		return nil, err
	}
	return orders, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanOrderRow(row rowScanner) (*domain.Order, error) {
	var order domain.Order
	var tableID, tableName string
	var queueNumber *int64
	var accessUntil, checkoutStart, checkoutDeadline *time.Time
	var rounding domain.RoundInfo
	if err := row.Scan(&order.ID, &order.Code, &order.OperationalSessionID, &order.CustomerSessionID,
		&tableID, &tableName, &order.ServiceType, &order.Status, &order.Payment,
		&order.TakeawayFeeRp, &order.TotalRp, &order.PaidRp, &order.RemainingDueRp,
		&queueNumber, &accessUntil, &order.Version,
		&order.Source, &rounding.Mode, &rounding.MultipleRp, &rounding.BeforeRp, &rounding.DeltaRp, &rounding.Revision, &order.CreatedAt,
		&checkoutStart, &checkoutDeadline, &order.CancelReason, &order.CustomerLabel); err != nil {
		return nil, err
	}
	order.CustomerLabelMissing = order.Source == "counter" && order.CustomerLabel == ""
	if tableID != "" {
		order.Table = &domain.Table{ID: tableID, Name: tableName}
	}
	if queueNumber != nil {
		order.QueueNumber = *queueNumber
	}
	if accessUntil != nil {
		order.AccessUntil = *accessUntil
	}
	if checkoutStart != nil && checkoutDeadline != nil {
		order.Checkout = domain.Checkout{Activated: true, StartedAt: *checkoutStart, DeadlineAt: *checkoutDeadline}
	}
	if rounding.Revision > 0 {
		rounding.AfterRp = order.TotalRp
		order.CashRounding = &rounding
	}
	return &order, nil
}

func (r *QueryRepository) loadItems(ctx context.Context, orders []*domain.Order) error {
	if len(orders) == 0 {
		return nil
	}
	ids := make([]string, len(orders))
	byOrder := make(map[string]*domain.Order, len(orders))
	for i, order := range orders {
		ids[i] = order.ID
		byOrder[order.ID] = order
	}
	rows, err := r.transactions.Query(ctx, `select order_id,id,coalesce(menu_id,''),work_group_id,menu_name_snapshot,quantity,unit_price_rp,total_rp,notes
		from order_items where order_id=any($1) order by order_id,id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID string
		var item domain.OrderItem
		if err := rows.Scan(&orderID, &item.ItemID, &item.MenuID, &item.WorkGroupID, &item.Name, &item.Quantity, &item.UnitPriceRp, &item.LineTotalRp, &item.Notes); err != nil {
			return err
		}
		item.Options = []domain.OrderOption{}
		if order := byOrder[orderID]; order != nil {
			order.Items = append(order.Items, item)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	return loadItemOptions(ctx, r.transactions, orders)
}

// loadItemOptions mengisi opsi tiap baris dengan satu query untuk semua order (bukan per order atau per baris).
// Tanpa ini baca order mengembalikan options:null, rincian kehilangan opsi dan pesan ulang gagal.
func loadItemOptions(ctx context.Context, q interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, orders []*domain.Order) error {
	ids := make([]string, len(orders))
	for i, order := range orders {
		ids[i] = order.ID
	}
	rows, err := q.Query(ctx, `select x.order_item_id,coalesce(o.group_id,''),x.group_name_snapshot,coalesce(x.option_id,''),x.option_name_snapshot,x.price_delta_rp
		from order_item_options x join order_items i on i.id=x.order_item_id left join menu_options o on o.id=x.option_id
		where i.order_id=any($1) order by x.order_item_id,x.option_name_snapshot`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	type slot struct{ order, item int }
	byItem := map[string]slot{}
	for oi, order := range orders {
		for index, item := range order.Items {
			byItem[item.ItemID] = slot{oi, index}
		}
	}
	for rows.Next() {
		var itemID string
		var option domain.OrderOption
		if err := rows.Scan(&itemID, &option.GroupID, &option.GroupName, &option.OptionID, &option.Name, &option.PriceRp); err != nil {
			return err
		}
		if at, ok := byItem[itemID]; ok {
			item := &orders[at.order].Items[at.item]
			item.Options = append(item.Options, option)
		}
	}
	return rows.Err()
}

func (r *QueryRepository) oneOrder(ctx context.Context, where string, arg any) (*domain.Order, error) {
	order, err := scanOrderRow(r.transactions.QueryRow(ctx, `select `+orderColumns+` from orders where `+where, arg))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrOrderNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := r.loadItems(ctx, []*domain.Order{order}); err != nil {
		return nil, err
	}
	return order, nil
}

func (r *QueryRepository) Order(ctx context.Context, orderID string) (*domain.Order, error) {
	return r.oneOrder(ctx, `id=$1`, orderID)
}

func (r *QueryRepository) OrderByCode(ctx context.Context, code string) (*domain.Order, error) {
	return r.oneOrder(ctx, `code=$1`, code)
}

func (r *QueryRepository) OrdersByStatus(ctx context.Context, status domain.OrderStatus) ([]*domain.Order, error) {
	// Queued work is served oldest first, and orders without a queue number
	// (not yet paid) sort last so the kitchen never starts on unpaid food.
	return r.scanOrders(ctx, `select `+orderColumns+` from orders where order_status=$1
		order by queue_number nulls last, code`, string(status))
}

func (r *QueryRepository) UntakenReserves(ctx context.Context, sessionID string) ([]*domain.Order, error) {
	return r.scanOrders(ctx, `select `+orderColumns+` from orders
		where operational_session_id=$1 and order_status='reserve_paid' order by code`, sessionID)
}

func (r *QueryRepository) UnsettledOrders(ctx context.Context, sessionID string) ([]*domain.Order, error) {
	return r.scanOrders(ctx, `select `+orderColumns+` from orders
		where operational_session_id=$1 and (order_status in ('awaiting_verification','awaiting_kitchen') or (order_status='awaiting_payment' and (checkout_deadline_at is null or checkout_deadline_at>=now()))
			or (order_status in ('queued','reserve_paid') and payment_status='partial'))
		order by code`, sessionID)
}

// OrdersByCustomerSession pages newest first on (created_at, id), the order
// of the orders_customer_idx index, so a deep page costs the same as page one.
func (r *QueryRepository) OrdersByCustomerSession(ctx context.Context, customerSessionID string, after *application.Cursor, limit int) ([]*domain.Order, error) {
	query := `select ` + orderColumns + ` from orders where customer_session_id=$1`
	args := []any{customerSessionID, limit}
	if after != nil {
		query += ` and (created_at < $3 or (created_at = $3 and id > $4))`
		args = append(args, after.At, after.ID)
	}
	return r.scanOrders(ctx, query+` order by created_at desc, id limit $2`, args...)
}

func (r *QueryRepository) PaymentsForOperationalSession(ctx context.Context, sessionID string) ([]domain.Payment, error) {
	return r.verifiedPayments(ctx, `o.operational_session_id=$1`, sessionID)
}

func (r *QueryRepository) PaymentsForOrder(ctx context.Context, orderID string) ([]domain.Payment, error) {
	return r.verifiedPayments(ctx, `p.order_id=$1`, orderID)
}

func (r *QueryRepository) verifiedPayments(ctx context.Context, where string, arg any) ([]domain.Payment, error) {
	rows, err := r.transactions.Query(ctx, `select p.id,p.order_id,p.method,p.amount_rp,p.cash_tendered_rp,p.cash_change_rp,
		coalesce(p.provider_reference,''),coalesce(p.receiving_account_key,''),coalesce(p.claimed_at,p.created_at),
		coalesce(p.verified_by,''),coalesce(p.verified_at,p.created_at)
		from payments p join orders o on o.id=p.order_id
		where `+where+` and p.status='verified' order by p.created_at, p.id`, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	payments := make([]domain.Payment, 0, 8)
	for rows.Next() {
		var payment domain.Payment
		if err := rows.Scan(&payment.ID, &payment.OrderID, &payment.Method, &payment.AmountRp,
			&payment.CashTenderedRp, &payment.CashChangeRp, &payment.ProviderReference, &payment.ReceivingAccountKey,
			&payment.ReceivedAt, &payment.VerifiedByID, &payment.VerifiedAt); err != nil {
			return nil, err
		}
		payments = append(payments, payment)
	}
	return payments, rows.Err()
}

// The refund row itself only records the promise; who paid it out, how, and
// when lives in refund_disbursements, so the two are read together.
const refundColumns = `r.id,r.order_id,r.amount_rp,r.reason,r.status,r.created_by,
	coalesce(d.actor_id,''),d.created_at,coalesce(d.method,''),coalesce(d.reference,'')`

const refundJoin = ` from refunds r left join refund_disbursements d on d.refund_id=r.id`

func (r *QueryRepository) scanRefunds(ctx context.Context, sql string, args ...any) ([]domain.Refund, error) {
	rows, err := r.transactions.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refunds := make([]domain.Refund, 0, 4)
	for rows.Next() {
		var refund domain.Refund
		var doneAt *time.Time
		if err := rows.Scan(&refund.ID, &refund.OrderID, &refund.AmountRp, &refund.Reason, &refund.Status,
			&refund.CreatedBy, &refund.DoneBy, &doneAt, &refund.DoneMethod, &refund.DoneRef); err != nil {
			return nil, err
		}
		if doneAt != nil {
			refund.DoneAt = *doneAt
			refund.MarkedDone = true
		}
		refunds = append(refunds, refund)
	}
	return refunds, rows.Err()
}

func (r *QueryRepository) RefundsForOperationalSession(ctx context.Context, sessionID string) ([]domain.Refund, error) {
	return r.scanRefunds(ctx, `select `+refundColumns+refundJoin+` join orders o on o.id=r.order_id
		where o.operational_session_id=$1 order by r.created_at, r.id`, sessionID)
}

func (r *QueryRepository) RefundsForOrder(ctx context.Context, orderID string) ([]domain.Refund, error) {
	return r.scanRefunds(ctx, `select `+refundColumns+refundJoin+` where r.order_id=$1 order by r.created_at, r.id`, orderID)
}

func (r *QueryRepository) RemovedItems(ctx context.Context, orderID string) ([]application.RemovedItem, error) {
	rows, err := r.transactions.Query(ctx, `select item_id,menu_name_snapshot,quantity from reserve_unavailable_items where order_id=$1 order by item_id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []application.RemovedItem{}
	for rows.Next() {
		var item application.RemovedItem
		if err := rows.Scan(&item.ID, &item.NameSnapshot, &item.Quantity); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *QueryRepository) RequirementsForOrder(ctx context.Context, orderID string) ([]domain.WorkRequirement, error) {
	rows, err := r.transactions.Query(ctx, `select id,order_id,work_group_id,status,required_quantity,completed_quantity,delivered_quantity,version
		from work_requirements where order_id=$1 order by work_group_id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	requirements := make([]domain.WorkRequirement, 0, 4)
	for rows.Next() {
		var requirement domain.WorkRequirement
		if err := rows.Scan(&requirement.ID, &requirement.OrderID, &requirement.GroupID, &requirement.Status,
			&requirement.RequiredQuantity, &requirement.CompletedQuantity, &requirement.DeliveredQuantity, &requirement.Version); err != nil {
			return nil, err
		}
		requirements = append(requirements, requirement)
	}
	return requirements, rows.Err()
}

var _ application.QueryRepository = (*QueryRepository)(nil)

// Transactions pages on (created_at desc, id), the same order the customer list
// uses. Search is a position() test, not LIKE, so a typed % or _ stays literal.
// ponytail: scans orders by created_at; add a partial index on paid orders if
// one venue's table ever makes this slow.
func (r *QueryRepository) Transactions(ctx context.Context, filter application.TransactionFilter, after *application.Cursor, limit int) ([]application.TransactionRow, error) {
	query := `select o.id,o.code,coalesce(o.table_name_snapshot,''),o.customer_label,coalesce(o.queue_number,0),o.service_type,o.order_status,
		coalesce((select p.method from payments p where p.order_id=o.id and p.status='verified' order by p.created_at,p.id limit 1),''),
		o.total_rp,
		coalesce((select sum(f.amount_rp) from refunds f where f.order_id=o.id and f.status='pending_return'),0),
		coalesce((select sum(f.amount_rp) from refunds f where f.order_id=o.id and f.status in ('done','allocated')),0),
		o.created_at
		from orders o where o.paid_rp>0 and ($1='' or position(lower($1) in lower(concat_ws(' ',o.code,o.table_name_snapshot,o.customer_label,'A-'||lpad(coalesce(o.queue_number,0)::text,2,'0'))))>0)
		and (not $2 or exists(select 1 from refunds f where f.order_id=o.id and f.status='pending_return'))`
	args := []any{filter.Search, filter.RefundPending, limit}
	if after != nil {
		query += ` and (o.created_at < $4 or (o.created_at = $4 and o.id > $5))`
		args = append(args, after.At, after.ID)
	}
	rows, err := r.transactions.Query(ctx, query+` order by o.created_at desc, o.id limit $3`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]application.TransactionRow, 0, limit)
	for rows.Next() {
		var t application.TransactionRow
		if err := rows.Scan(&t.OrderID, &t.Code, &t.Table, &t.CustomerLabel, &t.QueueNumber, &t.ServiceType, &t.Status, &t.Method, &t.TotalRp, &t.RefundPendingRp, &t.RefundDoneRp, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
