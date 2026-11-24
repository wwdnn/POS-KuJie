package entity

import (
	"encoding/json"
	"time"
)

type PrintJob struct {
	ID             string          `json:"id"`
	OrderID        string          `json:"order_id,omitempty"`
	Kind           string          `json:"kind"`
	Payload        json.RawMessage `json:"payload"`
	OriginalJobID  string          `json:"original_job_id,omitempty"`
	PrinterAddress string          `json:"printer_address,omitempty"`
	CreatedBy      string          `json:"created_by"`
	CreatedAt      time.Time       `json:"created_at"`
	// Status is the state of the latest attempt, or "pending" before any.
	Status   string         `json:"status"`
	Attempts []PrintAttempt `json:"attempts,omitempty"`
}

type PrintAttempt struct {
	ID         string    `json:"id"`
	JobID      string    `json:"job_id"`
	State      string    `json:"state"`
	Error      string    `json:"error,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	Recipient  string    `json:"recipient,omitempty"`
	ActorID    string    `json:"actor_id"`
	OccurredAt time.Time `json:"occurred_at"`
}
