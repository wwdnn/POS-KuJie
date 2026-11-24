package model

import (
	"encoding/json"
	"errors"
	"time"
)

const (
	MaxChangesPage = 100
	MaxPushBatch   = 25
)

var ErrCursorExpired = errors.New("cursor epoch mismatch")

type Change struct {
	Position   int64           `json:"position"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	Operation  string          `json:"type"`
	Payload    json.RawMessage `json:"data"`
}

type SyncPage struct {
	Changes []Change `json:"changes"`
	Cursor  string   `json:"cursor"`
	Epoch   string   `json:"epoch"`
	HasMore bool     `json:"has_more"`
}

type SyncEnvelope struct {
	ActionID   string           `json:"action_id"`
	Type       string           `json:"type"`
	Sequence   int64            `json:"device_sequence"`
	DependsOn  []string         `json:"depends_on"`
	OccurredAt time.Time        `json:"occurred_at"`
	Payload    json.RawMessage  `json:"payload"`
	Expected   map[string]int64 `json:"expected_versions"`
}

type SyncOutcome struct {
	ActionID        string `json:"action_id"`
	Outcome         string `json:"outcome"`
	BusinessApplied bool   `json:"business_applied"`
	DurablyArchived bool   `json:"durably_archived"`
	Code            string `json:"code,omitempty"`
}
