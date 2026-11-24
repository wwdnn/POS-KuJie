package entity

import "time"

type OrderStatus string

const (
	// OrderAwaitingKitchen: a reserve order waits for the kitchen to confirm item availability before the guest is asked to pay (FR19, FR20).
	OrderAwaitingKitchen      OrderStatus = "awaiting_kitchen"
	OrderAwaitingPayment      OrderStatus = "awaiting_payment"
	OrderAwaitingVerification OrderStatus = "awaiting_verification"
	OrderExpired              OrderStatus = "expired"
	OrderQueued               OrderStatus = "queued"
	// OrderReservePaid: a paid reserve order waits here until staff release it; the queue number is given on release (FR24, FR37).
	OrderReservePaid OrderStatus = "reserve_paid"
	OrderCancelled   OrderStatus = "cancelled"
	OrderCompleted   OrderStatus = "completed"
)

const (
	PaymentNotFound    PaymentStatus = "not_found"
	PaymentLateArrival PaymentStatus = "late_arrival"
)

type AccessWindow struct {
	ExpiresAt time.Time `json:"expires_at"`
}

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
	Reserve  ServiceType = "reserve"
)

// TakeawayFeeRp is only the seed value of cash_settings.takeaway_fee_rp; orders read the live setting.
const TakeawayFeeRp int64 = 2000

// Limits per order line, enforced by the server and mirrored by the clients.
const (
	MaxItemQuantity = 99
	MaxItemNotes    = 200
)

// RoundCash applies the admin rounding policy once to a cash total (FR102).
func RoundCash(total int64, mode string, multipleRp int64) (delta, after int64) {
	switch mode {
	case "up":
		after = ((total + multipleRp - 1) / multipleRp) * multipleRp
	case "down":
		after = (total / multipleRp) * multipleRp
	default:
		return 0, total
	}
	return after - total, after
}

type RoundInfo struct {
	Mode       string `json:"cash_rounding_mode"`
	MultipleRp int64  `json:"rounding_multiple_rp"`
	BeforeRp   int64  `json:"total_before_rp"`
	DeltaRp    int64  `json:"rounding_delta_rp"`
	AfterRp    int64  `json:"total_after_rp"`
	Revision   int64  `json:"configuration_revision"`
}

type OrderOption struct {
	GroupID   string `json:"group_id"`
	GroupName string `json:"group_name"`
	OptionID  string `json:"option_id"`
	Name      string `json:"name"`
	PriceRp   int64  `json:"price_rp"`
}

type OrderItemView struct {
	ItemID      string        `json:"item_id"`
	MenuID      string        `json:"menu_id"`
	Name        string        `json:"name"`
	WorkGroupID string        `json:"work_group_id"`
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

type OrderView struct {
	ID                   string          `json:"order_id"`
	Code                 string          `json:"order_code"`
	CustomerSessionID    string          `json:"-"`
	OperationalSessionID string          `json:"operational_session_id"`
	Table                *Table          `json:"table,omitempty"`
	ServiceType          ServiceType     `json:"service_type"`
	Status               OrderStatus     `json:"order_status"`
	Payment              PaymentStatus   `json:"payment_status"`
	Items                []OrderItemView `json:"items"`
	TakeawayFeeRp        int64           `json:"takeaway_fee_rp"`
	TotalRp              int64           `json:"total_due_rp"`
	PaidRp               int64           `json:"paid_rp"`
	RemainingDueRp       int64           `json:"remaining_due_rp"`
	Checkout             Checkout        `json:"checkout"`
	QueueNumber          int64           `json:"queue_number"`
	CancelReason         string          `json:"cancel_reason"`
	AccessUntil          time.Time       `json:"access_until"`
	Corrections          []Correction    `json:"corrections,omitempty"`
	Source               string          `json:"source"`         // counter | table | manual
	CustomerLabel        string          `json:"customer_label"` // FR122: nomor meja / nama pelanggan, hanya source=counter
	// CustomerLabelMissing is derived on read (counter order queued offline before FR122): UI marks it "perlu dilengkapi".
	CustomerLabelMissing bool       `json:"customer_label_missing,omitempty"`
	CashRounding         *RoundInfo `json:"cash_rounding,omitempty"`
	Version              int64      `json:"version"`
	CreatedAt            time.Time  `json:"created_at"`
	// SubmissionHash and Replayed never leave the server: they carry the
	// idempotency check between layers.
	SubmissionHash []byte `json:"-"`
	Replayed       bool   `json:"-"`
}

type PaymentView struct {
	ID                  string    `json:"payment_id"`
	OrderID             string    `json:"order_id"`
	Method              string    `json:"method"` // cash | qris
	AmountRp            int64     `json:"amount_rp"`
	CashTenderedRp      int64     `json:"cash_tendered_rp,omitempty"`
	CashChangeRp        int64     `json:"cash_change_rp,omitempty"`
	ProviderReference   string    `json:"provider_reference"`
	ReceivingAccountKey string    `json:"receiving_account_key,omitempty"`
	ReceivedAt          time.Time `json:"received_at"`
	VerifiedByID        string    `json:"verified_by_id"`
	VerifiedAt          time.Time `json:"verified_at"`
}

type RefundView struct {
	ID         string    `json:"refund_id"`
	OrderID    string    `json:"order_id"`
	AmountRp   int64     `json:"amount_rp"`
	Reason     string    `json:"reason"`
	Status     string    `json:"status"`
	CreatedBy  string    `json:"created_by"`
	MarkedDone bool      `json:"marked_done"`
	DoneBy     string    `json:"done_by"`
	DoneAt     time.Time `json:"done_at"`
	DoneMethod string    `json:"done_method"`
	DoneRef    string    `json:"done_ref"`
	// SourcePaymentID is the payment this refund hands back; it lets staff re-use that money on a new order.
	SourcePaymentID string `json:"-"`
}

type RefundDisbursement struct {
	ID        string    `json:"disbursement_id"`
	RefundID  string    `json:"refund_id"`
	Method    string    `json:"method"`
	AmountRp  int64     `json:"amount_rp"`
	ActorID   string    `json:"actor_id"`
	ActorRole string    `json:"actor_role"`
	Reference string    `json:"reference,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type Correction struct {
	ID        string    `json:"correction_id"`
	OrderID   string    `json:"order_id"`
	CreatedBy string    `json:"created_by"`
	Reason    string    `json:"reason"`
	Kind      string    `json:"kind"`
	AmountRp  int64     `json:"amount_rp"`
	ItemLines string    `json:"item_lines"`
	CreatedAt time.Time `json:"created_at"`
}

type WorkRequirementView struct {
	ID                string `json:"requirement_id"`
	OrderID           string `json:"order_id"`
	GroupID           string `json:"group_id"`
	Status            string `json:"status"`
	RequiredQuantity  int64  `json:"required_quantity"`
	CompletedQuantity int64  `json:"completed_quantity"`
	DeliveredQuantity int64  `json:"delivered_quantity"`
	Version           int64  `json:"version"`
}

type FulfillmentRecordView struct {
	ID            string    `json:"record_id"`
	RequirementID string    `json:"requirement_id"`
	Kind          string    `json:"kind"`
	Quantity      int64     `json:"quantity"`
	ActorID       string    `json:"actor_id"`
	CreatedAt     time.Time `json:"created_at"`
}

type WorkProgress struct {
	OrderID      string `json:"order_id"`
	GroupID      string `json:"group_id"`
	ProducedQty  int64  `json:"produced_qty"`
	DeliveredQty int64  `json:"delivered_qty"`
	RequiredQty  int64  `json:"required_qty"`
	Version      int64  `json:"version"`
}

// WorkDispatch records that a ticket for one work group was handed over,
// either by printer or by hand when the printer is dead.
type WorkDispatchView struct {
	ID           string    `json:"dispatch_id"`
	OrderID      string    `json:"order_id"`
	GroupID      string    `json:"group_id"`
	Method       string    `json:"method"`
	ActorID      string    `json:"actor_id"`
	DispatchedAt time.Time `json:"dispatched_at"`
}

type EmergencyNoteView struct {
	ID           string    `json:"note_id"`
	OrderCode    string    `json:"original_order_code"`
	MatchOrderID string    `json:"match_order_id,omitempty"`
	Items        string    `json:"items"`
	CreatedBy    string    `json:"created_by"`
	SessionID    string    `json:"operational_session_id"`
	CreatedAt    time.Time `json:"created_at"`
}
