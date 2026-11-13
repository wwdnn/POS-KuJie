package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type OrderRepository struct {
	transactions *TransactionRunner
}

// TakeawayFee reads the live fee. The row is shared with cash sales, so the
// customer and cashier channels always charge the same amount.
func (r *OrderRepository) TakeawayFee(ctx context.Context) (fee int64, err error) {
	err = r.transactions.QueryRow(ctx, `select takeaway_fee_rp from cash_settings where id=true`).Scan(&fee)
	return fee, err
}

func NewOrderRepository(transactions *TransactionRunner) *OrderRepository {
	return &OrderRepository{transactions: transactions}
}

func (r *OrderRepository) LockOpenSession(ctx context.Context) (domain.OperationalSession, error) {
	var session domain.OperationalSession
	err := r.transactions.QueryRow(ctx, `select id,status from operational_sessions where status <> 'closed' order by opened_at desc,id desc limit 1 for update`).Scan(&session.ID, &session.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return session, application.ErrNoOpenSession
	}
	return session, err
}

func (r *OrderRepository) LockCustomerSession(ctx context.Context, customerSessionID string) (string, error) {
	var tableID string
	err := r.transactions.QueryRow(ctx, `select coalesce(table_id,'') from customer_sessions where id=$1 and revoked_at is null and expires_at>now() for update`, customerSessionID).Scan(&tableID)
	return tableID, err
}

// An unclaimed order past its checkout deadline no longer blocks a new order (FR30);
// it is only marked expired when claimed, so the guard must not wait for that write.
func (r *OrderRepository) ActiveUnpaidOrder(ctx context.Context, customerSessionID string) (string, error) {
	var orderID string
	err := r.transactions.QueryRow(ctx, `select id from orders where customer_session_id=$1 and payment_status in ('unpaid','partial') and order_status not in ('cancelled','expired') and not (order_status='awaiting_payment' and checkout_deadline_at<now()) order by created_at desc limit 1`, customerSessionID).Scan(&orderID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return orderID, err
}

func (r *OrderRepository) ExistingOrder(ctx context.Context, orderID, customerSessionID string) (*domain.Order, error) {
	var order domain.Order
	err := r.transactions.QueryRow(ctx, `select id,code,service_type,order_status,payment_status,total_rp,paid_rp,remaining_due_rp,version,submission_hash from orders where id=$1 and customer_session_id=$2`, orderID, customerSessionID).Scan(
		&order.ID, &order.Code, &order.ServiceType, &order.Status, &order.Payment, &order.TotalRp, &order.PaidRp, &order.RemainingDueRp, &order.Version, &order.SubmissionHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &order, err
}

func (r *OrderRepository) Menu(ctx context.Context, menuID string) (*domain.MenuItem, error) {
	var menu domain.MenuItem
	err := r.transactions.QueryRow(ctx, `select id,name,work_group_id,price_rp,active,available from menu_items where id=$1`, menuID).Scan(
		&menu.ID, &menu.Name, &menu.WorkGroupID, &menu.PriceRp, &menu.Active, &menu.Available)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &menu, err
}

func (r *OrderRepository) Option(ctx context.Context, menuID, optionID string) (*domain.OrderOption, error) {
	var option domain.OrderOption
	err := r.transactions.QueryRow(ctx, `select o.group_id,o.id,o.name,o.price_delta_rp,g.name
		from menu_options o join option_groups g on g.id=o.group_id join menu_option_group_links l on l.group_id=o.group_id
		where l.menu_id=$1 and o.id=$2 and o.active and g.active`, menuID, optionID).Scan(
		&option.GroupID, &option.OptionID, &option.Name, &option.PriceRp, &option.GroupName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &option, err
}

func (r *OrderRepository) ValidateOptionSelection(ctx context.Context, menuID string, selection map[string]int) error {
	rows, err := r.transactions.Query(ctx, `select g.id,g.min_select,g.max_select from option_groups g join menu_option_group_links l on l.group_id=g.id where l.menu_id=$1 and g.active`, menuID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var groupID string
		var minimum, maximum int
		if err := rows.Scan(&groupID, &minimum, &maximum); err != nil {
			return err
		}
		if selection[groupID] < minimum {
			return application.InvalidOrder("Pilihan opsi wajib belum lengkap.")
		}
		if selection[groupID] > maximum {
			return application.InvalidOrder("Pilihan opsi melebihi batas grup.")
		}
		delete(selection, groupID)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(selection) != 0 {
		return application.ErrInvalidOrder
	}
	return nil
}

func (r *OrderRepository) NextOrderCode(ctx context.Context) (string, error) {
	var next int
	if err := r.transactions.QueryRow(ctx, `select nextval('order_code_sequence')`).Scan(&next); err != nil {
		return "", err
	}
	return fmt.Sprintf("P-%05d", next), nil
}

func (r *OrderRepository) SaveOrder(ctx context.Context, order domain.Order) error {
	tableID, tableName := "", ""
	if order.Table != nil {
		tableID = order.Table.ID
		if err := r.transactions.QueryRow(ctx, `select name from cafe_tables where id=$1`, tableID).Scan(&tableName); err != nil {
			return err
		}
	}
	subtotal := order.TotalRp - order.TakeawayFeeRp
	_, err := r.transactions.Exec(ctx, `insert into orders
		(id,code,operational_session_id,customer_session_id,table_id,table_name_snapshot,service_type,order_status,payment_status,subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,checkout_started_at,checkout_deadline_at,access_until,version,submission_hash)
		values($1,$2,$3,$4,nullif($5,''),$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
		order.ID, order.Code, order.OperationalSessionID, order.CustomerSessionID, tableID, tableName, order.ServiceType,
		order.Status, order.Payment, subtotal, order.TakeawayFeeRp, order.TotalRp, order.PaidRp, order.RemainingDueRp,
		nullTime(order.Checkout.StartedAt), nullTime(order.Checkout.DeadlineAt), order.AccessUntil, order.Version, order.SubmissionHash)
	if err != nil {
		return err
	}
	for _, item := range order.Items {
		if _, err := r.transactions.Exec(ctx, `insert into order_items(id,order_id,menu_id,work_group_id,menu_name_snapshot,quantity,unit_price_rp,total_rp,notes)
			values($1,$2,$3,$4,$5,$6,$7,$8,$9)`, item.ItemID, order.ID, item.MenuID, item.WorkGroupID, item.Name, item.Quantity, item.UnitPriceRp, item.LineTotalRp, item.Notes); err != nil {
			return err
		}
		for _, option := range item.Options {
			if _, err := r.transactions.Exec(ctx, `insert into order_item_options(order_item_id,option_id,group_name_snapshot,option_name_snapshot,price_delta_rp)
				values($1,$2,$3,$4,$5)`, item.ItemID, option.OptionID, option.GroupName, option.Name, option.PriceRp); err != nil {
				return err
			}
		}
	}
	return r.transactions.publishOrder(ctx, order.ID)
}

var _ application.OrderRepository = (*OrderRepository)(nil)

// nullTime maps the zero time (reserve order not yet confirmed, FR19) to NULL.
func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
