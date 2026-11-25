package model

import "time"

type OperationalSessionResponse struct {
	ID               string    `json:"session_id"`
	Status           string    `json:"status"`
	CashAccountID    string    `json:"cash_account_id"`
	PhysicalAmountRp int64     `json:"physical_amount_rp"`
	DifferenceReason string    `json:"difference_reason,omitempty"`
	OpenedAt         time.Time `json:"opened_at"`
	Version          int64     `json:"version"`
}

type OperationalSessionSummary struct {
	OperationalSessionResponse
	ClosedAt *time.Time `json:"closed_at,omitempty"`
	OpenedBy string     `json:"opened_by,omitempty"`
	ClosedBy string     `json:"closed_by,omitempty"`
}

type Cursor struct {
	At time.Time `json:"t"`
	ID string    `json:"i"`
}
