package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

// CashSaleRepository composes the order, payment, cash, and settings
// repositories so a counter sale writes every one of those rows inside the
// same transaction instead of four independent ones.
type CashSaleRepository struct {
	transactions *TransactionRunner
	*OrderRepository
	*PaymentRepository
	*CashRepository
	*SettingsRepository
}

func NewCashSaleRepository(transactions *TransactionRunner) *CashSaleRepository {
	return &CashSaleRepository{
		transactions:       transactions,
		OrderRepository:    NewOrderRepository(transactions),
		PaymentRepository:  NewPaymentRepository(transactions),
		CashRepository:     NewCashRepository(transactions),
		SettingsRepository: NewSettingsRepository(transactions),
	}
}

// SaveOrder and LockOpenSession exist on more than one embedded repository,
// so they are resolved explicitly here.
func (r *CashSaleRepository) SaveOrder(ctx context.Context, order domain.Order) error {
	return r.PaymentRepository.SaveOrder(ctx, order)
}

func (r *CashSaleRepository) LockOpenSession(ctx context.Context) (domain.OperationalSession, error) {
	return r.OrderRepository.LockOpenSession(ctx)
}

func (r *CashSaleRepository) ExistingOrderByID(ctx context.Context, orderID string) (*domain.Order, error) {
	var order domain.Order
	err := r.transactions.QueryRow(ctx, `select id,code,order_status,payment_status,total_rp,paid_rp,version from orders where id=$1`, orderID).Scan(
		&order.ID, &order.Code, &order.Status, &order.Payment, &order.TotalRp, &order.PaidRp, &order.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &order, err
}

func (r *CashSaleRepository) Table(ctx context.Context, tableID string) (*domain.Table, error) {
	var table domain.Table
	err := r.transactions.QueryRow(ctx, `select id,name,active from cafe_tables where id=$1`, tableID).Scan(&table.ID, &table.Name, &table.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &table, err
}

func (r *CashSaleRepository) SaveCounterOrder(ctx context.Context, order domain.Order) error {
	tableID, tableName := "", ""
	if order.Table != nil {
		tableID, tableName = order.Table.ID, order.Table.Name
	}
	rounding := domain.RoundInfo{Mode: "none"}
	if order.CashRounding != nil {
		rounding = *order.CashRounding
	}
	var subtotal int64
	for _, item := range order.Items {
		subtotal += item.LineTotalRp
	}
	_, err := r.transactions.Exec(ctx, `insert into orders
		(id,code,operational_session_id,table_id,table_name_snapshot,service_type,order_status,payment_status,queue_number,
		 subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,source,
		 rounding_mode,rounding_multiple_rp,rounding_before_rp,rounding_delta_rp,rounding_revision,
		 received_at,access_until,version,checkout_started_at,checkout_deadline_at,customer_label)
		values($1,$2,$3,nullif($4,''),$5,$6,$7,$8,nullif($9,0)::integer,$10,$11,$12,$13,$14,'counter',$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25)`,
		order.ID, order.Code, order.OperationalSessionID, tableID, tableName, order.ServiceType, order.Status, order.Payment, order.QueueNumber,
		subtotal, order.TakeawayFeeRp, order.TotalRp, order.PaidRp, order.RemainingDueRp,
		rounding.Mode, rounding.MultipleRp, rounding.BeforeRp, rounding.DeltaRp, rounding.Revision,
		order.AccessUntil, order.AccessUntil, order.Version, checkoutAt(order.Checkout, order.Checkout.StartedAt), checkoutAt(order.Checkout, order.Checkout.DeadlineAt), order.CustomerLabel)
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

// checkoutAt is NULL for an order with no QRIS window (a cash sale).
func checkoutAt(c domain.Checkout, at time.Time) *time.Time {
	if !c.Activated {
		return nil
	}
	return &at
}

var _ application.CashSaleRepository = (*CashSaleRepository)(nil)
