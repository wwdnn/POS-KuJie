package application

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

// MaxClockSkew: an offline action stamped further ahead than this cannot be
// trusted as written by the claimed device clock, so it is quarantined (FR96).
// ponytail: only trigger; add device-binding/role checks when sync gains device identity.
const MaxClockSkew = 5 * time.Minute

var (
	ErrQuarantineNotFound = errors.New("quarantined action not found")
	ErrQuarantineResolved = errors.New("quarantined action already resolved")
	ErrPaperNumberUsed    = errors.New("paper number already recorded in this session")
)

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

type QuarantineRepository interface {
	Save(ctx context.Context, q QuarantinedAction) error
	List(ctx context.Context, status string, after *Cursor, limit int) ([]QuarantinedAction, error)
	// Resolve returns the row after update; ErrQuarantineNotFound/ErrQuarantineResolved otherwise.
	Resolve(ctx context.Context, actionID, status, by, note string, at time.Time) (QuarantinedAction, error)
}

type QuarantineService struct {
	transactions TransactionRunner
	repository   QuarantineRepository
}

func NewQuarantineService(t TransactionRunner, r QuarantineRepository) *QuarantineService {
	return &QuarantineService{t, r}
}

// Archive is idempotent on action_id: a phone resending the batch changes nothing.
func (s *QuarantineService) Archive(ctx context.Context, q QuarantinedAction) error {
	q.Status, q.ReceivedAt = "quarantined", q.ReceivedAt.UTC()
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error { return s.repository.Save(ctx, q) })
}

func (s *QuarantineService) List(ctx context.Context, status string, after *Cursor, limit int) ([]QuarantinedAction, *Cursor, error) {
	if status == "" {
		status = "quarantined"
	}
	if status != "quarantined" && status != "approved" && status != "rejected" || limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []QuarantinedAction
	var err error
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		rows, err = s.repository.List(ctx, status, after, limit+1)
		return err
	})
	var next *Cursor
	if err == nil && len(rows) > limit {
		rows = rows[:limit]
		next = &Cursor{At: rows[limit-1].ReceivedAt, ID: rows[limit-1].ActionID}
	}
	return rows, next, err
}

// Resolve records the admin's decision. It never replays the action: the
// admin re-enters the business effect through the normal online action.
func (s *QuarantineService) Resolve(ctx context.Context, actionID, decision, by, note string, at time.Time) (QuarantinedAction, error) {
	if decision != "approved" && decision != "rejected" || actionID == "" || by == "" {
		return QuarantinedAction{}, ErrInvalidAction
	}
	var q QuarantinedAction
	err := s.transactions.WithinTransaction(ctx, func(ctx context.Context) (err error) {
		q, err = s.repository.Resolve(ctx, actionID, decision, by, note, at.UTC())
		return err
	})
	return q, err
}
