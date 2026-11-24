package entity

import "time"

// Order maps orders. Pointer columns are nullable; the rest carry the table defaults explicitly.
type Order struct {
	ID                   string     `gorm:"column:id;primaryKey"`
	Code                 string     `gorm:"column:code"`
	OperationalSessionID *string    `gorm:"column:operational_session_id"`
	CustomerSessionID    *string    `gorm:"column:customer_session_id"`
	TableID              *string    `gorm:"column:table_id"`
	TableNameSnapshot    string     `gorm:"column:table_name_snapshot"`
	ServiceType          string     `gorm:"column:service_type"`
	OrderStatus          string     `gorm:"column:order_status"`
	PaymentStatus        string     `gorm:"column:payment_status"`
	QueueNumber          *int64     `gorm:"column:queue_number"`
	SubtotalRp           int64      `gorm:"column:subtotal_rp"`
	TakeawayFeeRp        int64      `gorm:"column:takeaway_fee_rp"`
	TotalRp              int64      `gorm:"column:total_rp"`
	PaidRp               int64      `gorm:"column:paid_rp"`
	RemainingDueRp       int64      `gorm:"column:remaining_due_rp"`
	Notes                string     `gorm:"column:notes"`
	CancelReason         string     `gorm:"column:cancel_reason"`
	Source               string     `gorm:"column:source"`
	RoundingMode         string     `gorm:"column:rounding_mode"`
	RoundingMultipleRp   int64      `gorm:"column:rounding_multiple_rp"`
	RoundingBeforeRp     int64      `gorm:"column:rounding_before_rp"`
	RoundingDeltaRp      int64      `gorm:"column:rounding_delta_rp"`
	RoundingRevision     int64      `gorm:"column:rounding_revision"`
	CheckoutStartedAt    *time.Time `gorm:"column:checkout_started_at"`
	CheckoutDeadlineAt   *time.Time `gorm:"column:checkout_deadline_at"`
	AccessUntil          *time.Time `gorm:"column:access_until"`
	CreatedAt            time.Time  `gorm:"column:created_at"`
	UpdatedAt            time.Time  `gorm:"column:updated_at"`
	Version              int64      `gorm:"column:version"`
	SubmissionHash       []byte     `gorm:"column:submission_hash"`
	CustomerLabel        string     `gorm:"column:customer_label"`
}

func (Order) TableName() string { return "orders" }

// OrderItem maps order_items.
type OrderItem struct {
	ID               string  `gorm:"column:id;primaryKey"`
	OrderID          string  `gorm:"column:order_id"`
	MenuID           *string `gorm:"column:menu_id"`
	WorkGroupID      string  `gorm:"column:work_group_id"`
	MenuNameSnapshot string  `gorm:"column:menu_name_snapshot"`
	Quantity         int     `gorm:"column:quantity"`
	UnitPriceRp      int64   `gorm:"column:unit_price_rp"`
	TotalRp          int64   `gorm:"column:total_rp"`
	Notes            string  `gorm:"column:notes"`
}

func (OrderItem) TableName() string { return "order_items" }

// OrderItemOption maps order_item_options (composite key, never updated).
type OrderItemOption struct {
	OrderItemID        string  `gorm:"column:order_item_id;primaryKey"`
	OptionID           *string `gorm:"column:option_id"`
	GroupNameSnapshot  string  `gorm:"column:group_name_snapshot"`
	OptionNameSnapshot string  `gorm:"column:option_name_snapshot;primaryKey"`
	PriceDeltaRp       int64   `gorm:"column:price_delta_rp"`
}

func (OrderItemOption) TableName() string { return "order_item_options" }

// OrderItemOptionRow is an option read back with its live group id (null once the option is gone).
type OrderItemOptionRow struct {
	OrderItemID        string `gorm:"column:order_item_id"`
	GroupID            string `gorm:"column:group_id"`
	GroupNameSnapshot  string `gorm:"column:group_name_snapshot"`
	OptionID           string `gorm:"column:option_id"`
	OptionNameSnapshot string `gorm:"column:option_name_snapshot"`
	PriceDeltaRp       int64  `gorm:"column:price_delta_rp"`
}

// WorkRequirement maps work_requirements (written when payment is verified, T105).
type WorkRequirement struct {
	ID                string `gorm:"column:id;primaryKey"`
	OrderID           string `gorm:"column:order_id"`
	WorkGroupID       string `gorm:"column:work_group_id"`
	Status            string `gorm:"column:status"`
	RequiredQuantity  int64  `gorm:"column:required_quantity"`
	CompletedQuantity int64  `gorm:"column:completed_quantity"`
	DeliveredQuantity int64  `gorm:"column:delivered_quantity"`
	Version           int64  `gorm:"column:version"`
}

func (WorkRequirement) TableName() string { return "work_requirements" }

// MenuItem is the priced catalog row an order line is built from.
type MenuItem struct {
	ID          string `gorm:"column:id;primaryKey"`
	Name        string `gorm:"column:name"`
	WorkGroupID string `gorm:"column:work_group_id"`
	PriceRp     int64  `gorm:"column:price_rp"`
	Active      bool   `gorm:"column:active"`
	Available   bool   `gorm:"column:available"`
}

func (MenuItem) TableName() string { return "menu_items" }

// MenuOptionPick is one selectable option of a menu, with its group name.
type MenuOptionPick struct {
	GroupID      string `gorm:"column:group_id"`
	OptionID     string `gorm:"column:option_id"`
	Name         string `gorm:"column:name"`
	PriceDeltaRp int64  `gorm:"column:price_delta_rp"`
	GroupName    string `gorm:"column:group_name"`
}

// OptionGroupLimit is the min/max selection rule of one option group linked to a menu.
type OptionGroupLimit struct {
	ID        string `gorm:"column:id"`
	MinSelect int    `gorm:"column:min_select"`
	MaxSelect int    `gorm:"column:max_select"`
}

// Payment maps payments (read side: receipt).
type Payment struct {
	ID                  string     `gorm:"column:id;primaryKey"`
	OrderID             string     `gorm:"column:order_id"`
	Method              string     `gorm:"column:method"`
	Status              string     `gorm:"column:status"`
	AmountRp            int64      `gorm:"column:amount_rp"`
	CashTenderedRp      int64      `gorm:"column:cash_tendered_rp"`
	CashChangeRp        int64      `gorm:"column:cash_change_rp"`
	ReceivingAccountKey string     `gorm:"column:receiving_account_key"`
	ProviderReference   *string    `gorm:"column:provider_reference"`
	ClaimedAt           *time.Time `gorm:"column:claimed_at"`
	VerifiedAt          *time.Time `gorm:"column:verified_at"`
	VerifiedBy          *string    `gorm:"column:verified_by"`
	CreatedAt           time.Time  `gorm:"column:created_at"`
}

func (Payment) TableName() string { return "payments" }

// Refund maps refunds (read side: the customer summary only needs amount and status).
type Refund struct {
	ID       string `gorm:"column:id;primaryKey"`
	OrderID  string `gorm:"column:order_id"`
	Status   string `gorm:"column:status"`
	AmountRp int64  `gorm:"column:amount_rp"`
}

func (Refund) TableName() string { return "refunds" }

// RemovedItem maps reserve_unavailable_items (read side).
type RemovedItem struct {
	ItemID           string `gorm:"column:item_id"`
	MenuNameSnapshot string `gorm:"column:menu_name_snapshot"`
	Quantity         int    `gorm:"column:quantity"`
}

func (RemovedItem) TableName() string { return "reserve_unavailable_items" }

// TransactionRow is one Riwayat line, produced by a select with sub-queries.
type TransactionRow struct {
	OrderID         string    `gorm:"column:order_id"`
	Code            string    `gorm:"column:code"`
	Table           string    `gorm:"column:table_name"`
	CustomerLabel   string    `gorm:"column:customer_label"`
	QueueNumber     int64     `gorm:"column:queue_number"`
	ServiceType     string    `gorm:"column:service_type"`
	Status          string    `gorm:"column:order_status"`
	Method          string    `gorm:"column:method"`
	TotalRp         int64     `gorm:"column:total_rp"`
	RefundPendingRp int64     `gorm:"column:refund_pending_rp"`
	RefundDoneRp    int64     `gorm:"column:refund_done_rp"`
	CreatedAt       time.Time `gorm:"column:created_at"`
}
