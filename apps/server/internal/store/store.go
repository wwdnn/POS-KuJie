package store

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/thekujie/server/internal/domain"
	"time"
)

var (
	ErrConflict    = errors.New("conflict")
	ErrNotFound    = errors.New("not found")
	ErrIdempotency = errors.New("idempotency key reused")
	ErrLocked      = errors.New("account locked")
	ErrInvalid     = errors.New("invalid input")
	ErrDuplicate   = errors.New("duplicate retry")
)

type Action struct {
	ID         string          `json:"action_id"`
	Type       string          `json:"type"`
	Payload    json.RawMessage `json:"payload"`
	OccurredAt time.Time       `json:"occurred_at"`
}
type Store interface {
	Ping(context.Context) error
	Close() error
	AddUser(context.Context, domain.StaffUser) error
	Login(context.Context, string, string, time.Time) (domain.StaffUser, string, error)
	UserByToken(context.Context, string) (domain.StaffUser, error)
	Logout(context.Context, string) error
	CurrentSession(context.Context) (domain.OperationalSession, error)
	ApplyAction(context.Context, domain.StaffUser, Action) (any, error)
	TableByToken(context.Context, string) (*domain.Table, error)
	Catalog(context.Context) ([]domain.MenuCategory, []domain.MenuItem, []domain.OptionGroup)
	CatalogSnapshot(context.Context) CatalogSnapshot
}
