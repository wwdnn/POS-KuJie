package model

import "time"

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
