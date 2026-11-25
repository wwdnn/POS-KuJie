package model

const ExportJobKind = "sheets.export"

type ExportQueued struct {
	SessionID string `json:"session_id"`
	Queued    bool   `json:"queued"`
}
