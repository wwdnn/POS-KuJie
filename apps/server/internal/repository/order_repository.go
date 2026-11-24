package repository

import (
	"errors"
	"fmt"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// OrderRepository is the write side of customer orders. Every method runs in the
// transaction the use case opened; none of them opens its own.
type OrderRepository struct {
	Repository[entity.Order]
}

func NewOrderRepository() *OrderRepository { return &OrderRepository{} }

// LockOpenSession locks the newest non-closed shift. nil, nil when no shift is open.
func (r *OrderRepository) LockOpenSession(tx *gorm.DB) (*entity.OperationalSession, error) {
	var s entity.OperationalSession
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("status <> ?", "closed").
		Order("opened_at DESC, id DESC").Limit(1).Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &s, err
}

// LockCustomerSession locks the live guest session; ErrRecordNotFound when it is gone.
func (r *OrderRepository) LockCustomerSession(tx *gorm.DB, id string) (*entity.CustomerSession, error) {
	var s entity.CustomerSession
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND revoked_at IS NULL AND expires_at > now()", id).Take(&s).Error
	return &s, err
}

// ActiveUnpaidOrder: an unclaimed order past its checkout deadline no longer blocks a new
// one (FR30); it is only marked expired when claimed, so the guard must not wait for that write.
func (r *OrderRepository) ActiveUnpaidOrder(tx *gorm.DB, customerSessionID string) (string, error) {
	var ids []string
	err := tx.Model(&entity.Order{}).Where("customer_session_id = ?", customerSessionID).
		Where("payment_status IN ?", []string{"unpaid", "partial"}).
		Where("order_status NOT IN ?", []string{"cancelled", "expired"}).
		Where("NOT (order_status = 'awaiting_payment' AND checkout_deadline_at < now())").
		Order("created_at DESC").Limit(1).Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return "", err
	}
	return ids[0], nil
}

// Existing finds this guest's order under the idempotency key; nil, nil when none.
func (r *OrderRepository) Existing(tx *gorm.DB, orderID, customerSessionID string) (*entity.Order, error) {
	var o entity.Order
	err := tx.Where("id = ? AND customer_session_id = ?", orderID, customerSessionID).Take(&o).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &o, err
}

func (r *OrderRepository) Menu(tx *gorm.DB, menuID string) (*entity.MenuItem, error) {
	var m entity.MenuItem
	err := tx.Where("id = ?", menuID).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &m, err
}

// Option finds an active option that belongs to an active group linked to the menu.
func (r *OrderRepository) Option(tx *gorm.DB, menuID, optionID string) (*entity.MenuOptionPick, error) {
	var picks []entity.MenuOptionPick
	err := tx.Table("menu_options o").
		Select("o.group_id AS group_id, o.id AS option_id, o.name AS name, o.price_delta_rp AS price_delta_rp, g.name AS group_name").
		Joins("JOIN option_groups g ON g.id = o.group_id").
		Joins("JOIN menu_option_group_links l ON l.group_id = o.group_id").
		Where("l.menu_id = ? AND o.id = ? AND o.active AND g.active", menuID, optionID).Limit(1).Scan(&picks).Error
	if err != nil || len(picks) == 0 {
		return nil, err
	}
	return &picks[0], nil
}

// GroupLimits lists the active option groups linked to the menu with their min/max.
func (r *OrderRepository) GroupLimits(tx *gorm.DB, menuID string) ([]entity.OptionGroupLimit, error) {
	var out []entity.OptionGroupLimit
	err := tx.Table("option_groups g").Select("g.id, g.min_select, g.max_select").
		Joins("JOIN menu_option_group_links l ON l.group_id = g.id").
		Where("l.menu_id = ? AND g.active", menuID).Scan(&out).Error
	return out, err
}

// TakeawayFee reads the live fee. The row is shared with cash sales, so the
// customer and cashier channels always charge the same amount.
func (r *OrderRepository) TakeawayFee(tx *gorm.DB) (int64, error) {
	var fee int64
	err := tx.Table("cash_settings").Select("takeaway_fee_rp").Where("id = ?", true).Scan(&fee).Error
	return fee, err
}

// NextCode draws the next printed order code from order_code_sequence.
func (r *OrderRepository) NextCode(tx *gorm.DB) (string, error) {
	var next int
	// Raw: a sequence has no builder form.
	if err := tx.Raw(`select nextval('order_code_sequence')`).Scan(&next).Error; err != nil {
		return "", err
	}
	return fmt.Sprintf("P-%05d", next), nil
}

func (r *OrderRepository) TableName(tx *gorm.DB, tableID string) (string, error) {
	var name string
	err := tx.Table("cafe_tables").Select("name").Where("id = ?", tableID).Take(&name).Error
	return name, err
}

// Save inserts the order, its lines and their options.
func (r *OrderRepository) Save(tx *gorm.DB, o *entity.Order, items []entity.OrderItem, options []entity.OrderItemOption) error {
	if err := tx.Create(o).Error; err != nil {
		return err
	}
	if len(items) > 0 {
		if err := tx.Create(&items).Error; err != nil {
			return err
		}
	}
	if len(options) > 0 {
		return tx.Create(&options).Error
	}
	return nil
}

// Publish appends the order's current state to change_log in the caller's
// transaction, so a tablet pulling the feed sees exactly the writes that
// committed. One statement bumps the position and logs it.
func (r *OrderRepository) Publish(tx *gorm.DB, orderID string) error {
	// Raw: data-modifying CTE feeding an insert-select with jsonb aggregation.
	return tx.Exec(`with p as (update publication_state set position=position+1 where id=true returning position)
		insert into change_log(position,entity_type,entity_id,operation,payload)
		select p.position,'order',o.id,'order.upsert',jsonb_build_object('order_id',o.id,'order_code',o.code,'code',o.code,
			'service_type',o.service_type,'queue_number',o.queue_number,'table',jsonb_build_object('name',o.table_name_snapshot),'customer_label',o.customer_label,'source',o.source,
			'order_status',o.order_status,'payment_status',o.payment_status,'version',o.version,
			'total_due_rp',o.total_rp,'takeaway_fee_rp',o.takeaway_fee_rp,
			'removed_items',coalesce((select jsonb_agg(jsonb_build_object('id',u.item_id,'name_snapshot',u.menu_name_snapshot,'quantity',u.quantity) order by u.item_id) from reserve_unavailable_items u where u.order_id=o.id),'[]'::jsonb),
			'items',coalesce((select jsonb_agg(jsonb_build_object('menu_id',coalesce(i.menu_id,''),'name',i.menu_name_snapshot,'quantity',i.quantity,'notes',i.notes,
				'work_group_id',i.work_group_id,'options',coalesce((select jsonb_agg(jsonb_build_object('name',x.option_name_snapshot) order by x.option_name_snapshot)
					from order_item_options x where x.order_item_id=i.id),'[]'::jsonb)) order by i.id) from order_items i where i.order_id=o.id),'[]'::jsonb))
		from p, orders o where o.id=?`, orderID).Error
}
