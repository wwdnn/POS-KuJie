package domain

import "time"

// RoundingSettings is the admin-controlled cash rounding configuration (FR102).
// Changes only affect subsequent transactions.
type RoundingSettings struct {
	Mode          string `json:"cash_rounding_mode"`   // none | up | down
	MultipleRp    int64  `json:"rounding_multiple_rp"` // positive, rupiah
	TakeawayFeeRp int64  `json:"takeaway_fee_rp"`
	Revision      int64  `json:"configuration_revision"`
}

type CashMovement struct {
	ID         string    `json:"movement_id"`
	AccountID  string    `json:"account_id"`
	SessionID  string    `json:"operational_session_id,omitempty"`
	Direction  string    `json:"direction"` // in | out
	AmountRp   int64     `json:"amount_rp"`
	Kind       string    `json:"kind"` // payment_cash | refund_cash | manual_in | manual_out | transfer
	Reason     string    `json:"reason,omitempty"`
	RefID      string    `json:"ref_id,omitempty"` // payment_id | refund_id | transfer_id
	RecordedBy string    `json:"recorded_by"`
	Role       string    `json:"role"`
	OccurredAt time.Time `json:"occurred_at"`
	CreatedAt  time.Time `json:"created_at"`
}

type CashTransfer struct {
	ID         string    `json:"transfer_id"`
	SourceID   string    `json:"source_account_id"`
	DestID     string    `json:"destination_account_id"`
	AmountRp   int64     `json:"amount_rp"`
	Reason     string    `json:"reason"`
	RecordedBy string    `json:"recorded_by"`
	Role       string    `json:"role"`
	CreatedAt  time.Time `json:"created_at"`
}

type CashCount struct {
	ID           string    `json:"count_id"`
	AccountID    string    `json:"account_id"`
	SessionID    string    `json:"operational_session_id,omitempty"`
	PhysicalRp   int64     `json:"physical_amount_rp"`
	ExpectedRp   int64     `json:"expected_amount_rp"`
	DifferenceRp int64     `json:"difference_rp"`
	Reason       string    `json:"difference_reason,omitempty"`
	CountedBy    string    `json:"counted_by"`
	CreatedAt    time.Time `json:"created_at"`
}
