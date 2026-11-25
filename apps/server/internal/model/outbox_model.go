package model

import (
	"encoding/json"
	"errors"
)

const AlertJobKind = "telegram.alert"

var ErrInvalidOutboxJob = errors.New("outbox job needs id and kind")

type OutboxJob struct {
	ID       string
	Kind     string
	Payload  json.RawMessage
	Attempts int
}

type AlertPayload struct {
	Key    string `json:"key"`
	Detail string `json:"detail"`
	Active bool   `json:"active"`
}

type ExportPayload struct {
	SessionID string          `json:"session_id"`
	Report    json.RawMessage `json:"report"`
}
