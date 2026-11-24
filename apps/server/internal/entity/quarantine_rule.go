package entity

import (
	"encoding/json"
	"time"
)

// QuarantinedAction is an offline action archived but not applied (FR96).
type QuarantinedAction struct {
	ActionID       string          `json:"action_id"`
	ActionType     string          `json:"type"`
	ActorID        string          `json:"actor_id"`
	OccurredAt     time.Time       `json:"occurred_at"`
	ReceivedAt     time.Time       `json:"received_at"`
	Payload        json.RawMessage `json:"payload"`
	Reason         string          `json:"reason"`
	Status         string          `json:"status"`
	ResolvedBy     string          `json:"resolved_by,omitempty"`
	ResolvedAt     *time.Time      `json:"resolved_at,omitempty"`
	ResolutionNote string          `json:"resolution_note,omitempty"`
}
