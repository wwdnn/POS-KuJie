package entity

import "time"

// Rounding changes (FR102) only affect subsequent transactions.
type RoundingSettings struct {
	Mode          string `json:"cash_rounding_mode"`
	MultipleRp    int64  `json:"rounding_multiple_rp"`
	TakeawayFeeRp int64  `json:"takeaway_fee_rp"`
	Revision      int64  `json:"configuration_revision"`
}

type CashMovement struct {
	ID         string    `json:"movement_id"`
	AccountID  string    `json:"account_id"`
	SessionID  string    `json:"operational_session_id,omitempty"`
	Direction  string    `json:"direction"`
	AmountRp   int64     `json:"amount_rp"`
	Kind       string    `json:"kind"`
	Reason     string    `json:"reason,omitempty"`
	RefID      string    `json:"ref_id,omitempty"`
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
