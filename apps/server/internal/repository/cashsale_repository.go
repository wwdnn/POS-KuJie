package repository

import (
	"database/sql"
	"errors"
	"time"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
)

// CashSaleRepository writes counter orders (cash sale and QRIS sale).
type CashSaleRepository struct{}

func NewCashSaleRepository() *CashSaleRepository { return &CashSaleRepository{} }

func (r *CashSaleRepository) ExistingOrderByID(tx *gorm.DB, id string) (bool, error) {
	var ids []string
	err := tx.Table("orders").Where("id = ?", id).Limit(1).Pluck("id", &ids).Error
	return len(ids) > 0, err
}

// Table: nil, nil when the table does not exist.
func (r *CashSaleRepository) Table(tx *gorm.DB, id string) (*entity.Table, error) {
	var t entity.Table
	err := tx.Raw(`select id,name,active from cafe_tables where id=?`, id).Row().Scan(&t.ID, &t.Name, &t.Active)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

// SaveCounterOrder inserts the order, its lines and options. The caller publishes the change.
func (r *CashSaleRepository) SaveCounterOrder(tx *gorm.DB, o entity.OrderView) error {
	tableID, tableName := "", ""
	if o.Table != nil {
		tableID, tableName = o.Table.ID, o.Table.Name
	}
	rd := entity.RoundInfo{Mode: "none"}
	if o.CashRounding != nil {
		rd = *o.CashRounding
	}
	var subtotal int64
	for _, it := range o.Items {
		subtotal += it.LineTotalRp
	}
	if err := tx.Exec(`insert into orders
		(id,code,operational_session_id,table_id,table_name_snapshot,service_type,order_status,payment_status,queue_number,
		 subtotal_rp,takeaway_fee_rp,total_rp,paid_rp,remaining_due_rp,source,
		 rounding_mode,rounding_multiple_rp,rounding_before_rp,rounding_delta_rp,rounding_revision,
		 received_at,access_until,version,checkout_started_at,checkout_deadline_at,customer_label)
		values(?,?,?,nullif(?,''),?,?,?,?,nullif(?,0)::integer,?,?,?,?,?,'counter',?,?,?,?,?,?,?,?,?,?,?)`,
		o.ID, o.Code, o.OperationalSessionID, tableID, tableName, o.ServiceType, o.Status, o.Payment, o.QueueNumber,
		subtotal, o.TakeawayFeeRp, o.TotalRp, o.PaidRp, o.RemainingDueRp,
		rd.Mode, rd.MultipleRp, rd.BeforeRp, rd.DeltaRp, rd.Revision,
		o.AccessUntil, o.AccessUntil, o.Version, checkoutAt(o.Checkout, o.Checkout.StartedAt), checkoutAt(o.Checkout, o.Checkout.DeadlineAt), o.CustomerLabel).Error; err != nil {
		return err
	}
	for _, it := range o.Items {
		if err := tx.Exec(`insert into order_items(id,order_id,menu_id,work_group_id,menu_name_snapshot,quantity,unit_price_rp,total_rp,notes)
			values(?,?,?,?,?,?,?,?,?)`, it.ItemID, o.ID, it.MenuID, it.WorkGroupID, it.Name, it.Quantity, it.UnitPriceRp, it.LineTotalRp, it.Notes).Error; err != nil {
			return err
		}
		for _, op := range it.Options {
			if err := tx.Exec(`insert into order_item_options(order_item_id,option_id,group_name_snapshot,option_name_snapshot,price_delta_rp)
				values(?,?,?,?,?)`, it.ItemID, op.OptionID, op.GroupName, op.Name, op.PriceRp).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// checkoutAt is NULL for an order with no QRIS window (a cash sale).
func checkoutAt(c entity.Checkout, at time.Time) *time.Time {
	if !c.Activated {
		return nil
	}
	return &at
}
