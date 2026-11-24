package model

// ExportJobKind is the outbox kind the worker (T107) sends to Sheets.
const ExportJobKind = "sheets.export"

// ExportQueued is the 202 body of the session export.
type ExportQueued struct {
	SessionID string `json:"session_id"`
	Queued    bool   `json:"queued"`
}
