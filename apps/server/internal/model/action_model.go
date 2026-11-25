package model

import (
	"encoding/json"
	"errors"
	"time"
)

type ActionCommand struct {
	ScopeType  string
	ScopeID    string
	ActionID   string
	Type       string
	ActorID    string
	ActorRole  string
	Request    json.RawMessage
	EntityType string
	EntityID   string
	// Redact strips secrets (QR tokens) from what is persisted; the live reply keeps them.
	Redact func(json.RawMessage) json.RawMessage
}

type ActionResult struct {
	Outcome        string
	Response       json.RawMessage
	ChangePosition int64
}

var (
	ErrInvalidAction   = errors.New("invalid action")
	ErrInvalidCatalog  = errors.New("invalid catalog change")
	ErrVersionConflict = errors.New("version conflict")
	ErrActionIDReused  = errors.New("action id reused with different request")
)

type ActionRequest struct {
	ID         string          `json:"action_id"`
	Type       string          `json:"type"`
	Payload    json.RawMessage `json:"payload"`
	OccurredAt time.Time       `json:"occurred_at"`
}
