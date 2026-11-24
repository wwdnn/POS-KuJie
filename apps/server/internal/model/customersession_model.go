package model

import "time"

// CreateCustomerSessionRequest: a table QR names its table; the general reserve
// link (Entry "reserve") names none and never gets one (FR84).
type CreateCustomerSessionRequest struct {
	TableID string    `json:"table_id"`
	Entry   string    `json:"entry"`
	At      time.Time `json:"-"`
}

// CustomerSessionResponse. Token is the raw cookie value and is never serialised.
type CustomerSessionResponse struct {
	ID        string `json:"session_id"`
	TableID   string `json:"table_id"`
	Token     string `json:"-"`
	CSRFToken string `json:"-"`
}
