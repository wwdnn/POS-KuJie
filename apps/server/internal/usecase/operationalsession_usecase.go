package usecase

import (
	"context"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// T102 covers the read side only (current, history). Open/stop/resume/close go
// through POST /staff/actions and move with the action ledger (T106).
type OperationalSessionUseCase struct {
	DB                           *gorm.DB
	Log                          *logrus.Logger
	Validate                     *validator.Validate
	OperationalSessionRepository *repository.OperationalSessionRepository
}

func NewOperationalSessionUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate,
	operationalSessionRepository *repository.OperationalSessionRepository) *OperationalSessionUseCase {
	return &OperationalSessionUseCase{DB: db, Log: logger, Validate: validate, OperationalSessionRepository: operationalSessionRepository}
}

// Current reports the open shift. No shift is a normal state, not a failure:
// clients overwrite any cached session with status "not_open".
func (c *OperationalSessionUseCase) Current(ctx context.Context) (*model.OperationalSessionResponse, error) {
	open, err := c.OperationalSessionRepository.FindOpen(c.DB.WithContext(ctx))
	if err != nil {
		c.Log.WithError(err).Error("error reading current session")
		return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibaca.")
	}
	if open == nil {
		return &model.OperationalSessionResponse{Status: string(domain.NotOpen)}, nil
	}
	return converter.OperationalSessionToResponse(open), nil
}

// History returns newest shifts first. It reads limit+1 rows so the caller
// learns whether another page exists without a count query.
type OpenSessionCommand struct {
	SessionID, MovementID, CashAccountID, DifferenceReason, ActorID, ActorRole string
	PhysicalAmountRp                                                           int64
	At                                                                         time.Time
}

type ReserveDecision struct {
	OrderID  string `json:"order_id"`
	Reason   string `json:"reason"`
	RefundID string `json:"refund_id"`
}

func (c *OperationalSessionUseCase) Open(tx *gorm.DB, cmd OpenSessionCommand) (*model.OperationalSessionResponse, error) {
	if cmd.SessionID == "" || cmd.MovementID == "" || cmd.CashAccountID == "" || cmd.ActorID == "" || cmd.PhysicalAmountRp < 0 {
		return nil, model.ErrInvalidSession
	}
	if err := c.OperationalSessionRepository.LockPublication(tx); err != nil {
		return nil, err
	}
	open, err := c.OperationalSessionRepository.FindOpen(tx)
	if err != nil {
		return nil, err
	}
	if open != nil {
		if open.ID == cmd.SessionID {
			return converter.OperationalSessionToResponse(open), nil
		}
		return nil, model.ErrSessionAlreadyOpen
	}
	if old, err := c.OperationalSessionRepository.LockByID(tx, cmd.SessionID); err != nil || old != nil {
		if err != nil {
			return nil, err
		}
		return nil, model.ErrSessionAlreadyOpen
	}
	actor := cmd.ActorID
	s := &entity.OperationalSession{ID: cmd.SessionID, Status: string(domain.ActiveAccepting), CashAccountID: cmd.CashAccountID, OpenedBy: &actor, PhysicalAmountRp: cmd.PhysicalAmountRp, DifferenceReason: cmd.DifferenceReason, OpenedAt: cmd.At.UTC(), Version: 1}
	if err := c.OperationalSessionRepository.CreateSession(tx, s); err != nil {
		return nil, err
	}
	if cmd.PhysicalAmountRp > 0 {
		if err := c.OperationalSessionRepository.SaveOpeningMovement(tx, cmd.MovementID, cmd.CashAccountID, cmd.SessionID, cmd.ActorID, cmd.ActorRole, cmd.PhysicalAmountRp, cmd.At.UTC()); err != nil {
			return nil, err
		}
	}
	return converter.OperationalSessionToResponse(s), nil
}

func (c *OperationalSessionUseCase) Transition(tx *gorm.DB, id, from, to string, version int64, at time.Time) (*model.OperationalSessionResponse, error) {
	s, err := c.OperationalSessionRepository.LockByID(tx, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, model.ErrNoOpenSession
	}
	if s.Status == to {
		return converter.OperationalSessionToResponse(s), nil
	}
	if s.Status != from || s.Version != version {
		return nil, model.ErrInvalidSession
	}
	s, err = c.OperationalSessionRepository.UpdateStatus(tx, id, to, version, at.UTC())
	if err != nil {
		return nil, err
	}
	return converter.OperationalSessionToResponse(s), nil
}

func (c *OperationalSessionUseCase) Close(tx *gorm.DB, id string, version int64, countID string, decisions []ReserveDecision, actor string, at time.Time) (*model.OperationalSessionResponse, error) {
	s, err := c.OperationalSessionRepository.LockByID(tx, id)
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, model.ErrNoOpenSession
	}
	if s.Status == string(domain.Closed) {
		return converter.OperationalSessionToResponse(s), nil
	}
	if s.Status != string(domain.StoppedAccepting) || s.Version != version {
		return nil, model.ErrInvalidSession
	}
	if n, err := c.OperationalSessionRepository.UnsettledCount(tx, id); err != nil || n > 0 {
		if err != nil {
			return nil, err
		}
		return nil, model.ErrClosingBlocked
	}
	if ok, err := c.OperationalSessionRepository.HasFinalCount(tx, id, countID); err != nil || !ok {
		if err != nil {
			return nil, err
		}
		return nil, model.ErrFinalCountRequired
	}
	reserves, err := c.OperationalSessionRepository.UntakenReserves(tx, id)
	if err != nil {
		return nil, err
	}
	byID := map[string]ReserveDecision{}
	for _, d := range decisions {
		if d.OrderID == "" || d.Reason == "" {
			return nil, model.ErrInvalidSession
		}
		byID[d.OrderID] = d
	}
	for _, reserve := range reserves {
		d, ok := byID[reserve.ID]
		if !ok {
			return nil, model.ErrReserveUndecided
		}
		if err := c.OperationalSessionRepository.CancelUntakenReserve(tx, reserve, d.Reason, d.RefundID, actor, at.UTC()); err != nil {
			return nil, err
		}
	}
	closed, err := c.OperationalSessionRepository.UpdateStatus(tx, id, string(domain.Closed), version, at.UTC())
	if err != nil {
		return nil, err
	}
	return converter.OperationalSessionToResponse(closed), nil
}

func (c *OperationalSessionUseCase) History(ctx context.Context, after *model.Cursor, limit int) ([]model.OperationalSessionSummary, *model.Cursor, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := c.OperationalSessionRepository.List(c.DB.WithContext(ctx), after, limit+1)
	if err != nil {
		c.Log.WithError(err).Error("error listing sessions")
		return nil, nil, model.ProblemInternal("Terjadi kesalahan", "Coba lagi.")
	}
	var next *model.Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		next = &model.Cursor{At: rows[limit-1].OpenedAt, ID: rows[limit-1].ID}
	}
	out := make([]model.OperationalSessionSummary, 0, len(rows))
	for i := range rows {
		out = append(out, converter.OperationalSessionToSummary(&rows[i]))
	}
	return out, next, nil
}

// CloseInTx runs Close in its own transaction (REST close; the action path already has one).
func (c *OperationalSessionUseCase) CloseInTx(ctx context.Context, id string, version int64, countID string, decisions []ReserveDecision, actor string, at time.Time) (closed *model.OperationalSessionResponse, err error) {
	err = c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) (e error) {
		closed, e = c.Close(tx, id, version, countID, decisions, actor, at)
		return e
	})
	return closed, err
}
