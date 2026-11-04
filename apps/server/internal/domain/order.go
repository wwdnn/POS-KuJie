package domain

import "time"

type OrderStatus string

const (
	OrderAwaitingPayment      OrderStatus = "awaiting_payment"
	OrderAwaitingVerification OrderStatus = "awaiting_verification"
	OrderExpired              OrderStatus = "expired"
	OrderQueued               OrderStatus = "queued"
)

type PaymentStatus string

const (
	PaymentUnpaid   PaymentStatus = "unpaid"
	PaymentPartial  PaymentStatus = "partial"
	PaymentVerified PaymentStatus = "verified"
)

type ServiceType string

const (
	DineIn   ServiceType = "dine_in"
	Takeaway ServiceType = "takeaway"
)

const TakeawayFeeRp int64 = 2000

type OrderOption struct {
	GroupID  string `json:"group_id"`
	OptionID string `json:"option_id"`
	Name     string `json:"name"`
	PriceRp  int64  `json:"price_rp"`
}

type OrderItem struct {
	ItemID      string        `json:"item_id"`
	MenuID      string        `json:"menu_id"`
	Name        string        `json:"name"`
	Quantity    int           `json:"quantity"`
	Notes       string        `json:"notes"`
	Options     []OrderOption `json:"options"`
	UnitPriceRp int64         `json:"unit_price_rp"`
	LineTotalRp int64         `json:"line_total_rp"`
}

type Checkout struct {
	Activated  bool      `json:"activated"`
	StartedAt  time.Time `json:"started_at"`
	DeadlineAt time.Time `json:"deadline_at"`
}

type Order struct {
	ID                   string        `json:"order_id"`
	Code                 string        `json:"order_code"`
	CustomerSessionID    string        `json:"-"`
	OperationalSessionID string        `json:"operational_session_id"`
	Table                *Table        `json:"table,omitempty"`
	ServiceType          ServiceType   `json:"service_type"`
	Status               OrderStatus   `json:"order_status"`
	Payment              PaymentStatus `json:"payment_status"`
	Items                []OrderItem   `json:"items"`
	TakeawayFeeRp        int64         `json:"takeaway_fee_rp"`
	TotalRp              int64         `json:"total_due_rp"`
	PaidRp               int64         `json:"paid_rp"`
	RemainingDueRp       int64         `json:"remaining_due_rp"`
	Checkout             Checkout      `json:"checkout"`
	QueueNumber          int64         `json:"queue_number"`
	Version              int64         `json:"version"`
}

type Payment struct {
	ID                string    `json:"payment_id"`
	OrderID           string    `json:"order_id"`
	AmountRp          int64     `json:"amount_rp"`
	ProviderReference string    `json:"provider_reference"`
	ReceivedAt        time.Time `json:"received_at"`
	VerifiedByID      string    `json:"verified_by_id"`
	VerifiedAt        time.Time `json:"verified_at"`
}

type Refund struct {
	ID       string `json:"refund_id"`
	OrderID  string `json:"order_id"`
	AmountRp int64  `json:"amount_rp"`
	Reason   string `json:"reason"`
	Status   string `json:"status"`
}
