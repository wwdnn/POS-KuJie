package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrSessionAlreadyOpen = errors.New("an operational session is already open")
	ErrReserveUndecided   = errors.New("untaken reserve needs a closing decision")
	ErrNoOpenSession      = errors.New("no operational session is open")
	ErrInvalidSession     = errors.New("invalid operational session command")
	ErrClosingBlocked     = errors.New("orders are still unsettled")
	ErrFinalCountRequired = errors.New("closing needs a physical count of this session's drawer")
)

type OperationalSessionRepository interface {
	LockPublication(ctx context.Context) error
	OpenSession(ctx context.Context) (*domain.OperationalSession, error)
	SessionByID(ctx context.Context, id string) (*domain.OperationalSession, error)
	SaveSession(ctx context.Context, session domain.OperationalSession) error
	UpdateSessionStatus(ctx context.Context, id string, status domain.SessionStatus, expectedVersion int64, at time.Time) (domain.OperationalSession, error)
	SaveOpeningMovement(ctx context.Context, movement domain.CashMovement) error
	UnsettledCount(ctx context.Context, sessionID string) (int, error)
	HasFinalCount(ctx context.Context, sessionID, countID string) (bool, error)
	// Reserve tidak diambil: daftar reserve lunas yang belum diambil, dan penyelesaiannya saat closing.
	UntakenReserves(ctx context.Context, sessionID string) ([]domain.Order, error)
	CancelUntakenReserve(ctx context.Context, order domain.Order, reason, refundID, actorID string, at time.Time) error
	ListSessions(ctx context.Context, after *Cursor, limit int) ([]SessionSummary, error)
}

// SessionSummary is one history row. Actor ids are filled for every row and
// the HTTP layer decides who may see them.
type SessionSummary struct {
	domain.OperationalSession
	ClosedAt *time.Time `json:"closed_at,omitempty"`
	OpenedBy string     `json:"opened_by,omitempty"`
	ClosedBy string     `json:"closed_by,omitempty"`
}

// Cursor is the keyset position: the last row of the previous page. Shift
// history and customer orders share it: a timestamp plus an id as tiebreak.
type Cursor struct {
	At time.Time `json:"t"`
	ID string    `json:"i"`
}

// History returns newest shifts first. It reads limit+1 rows so the caller
// learns whether another page exists without a count query.
func (s *OperationalSessionService) History(ctx context.Context, after *Cursor, limit int) (rows []SessionSummary, next *Cursor, err error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		rows, err = s.repository.ListSessions(ctx, after, limit+1)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[limit-1]
		next = &Cursor{At: last.OpenedAt, ID: last.ID}
	}
	return rows, next, nil
}

type OperationalSessionService struct {
	transactions TransactionRunner
	repository   OperationalSessionRepository
}

func NewOperationalSessionService(transactions TransactionRunner, repository OperationalSessionRepository) *OperationalSessionService {
	return &OperationalSessionService{transactions: transactions, repository: repository}
}

type OpenSessionCommand struct {
	SessionID        string
	MovementID       string
	CashAccountID    string
	PhysicalAmountRp int64
	DifferenceReason string
	ActorID          string
	ActorRole        string
	At               time.Time
}

// Open starts a shift and books the counted opening float into the drawer in
// the same transaction. Two cashiers opening at once must not both succeed:
// the second would start a shift whose drawer already holds the first one's
// money, and every later count would be wrong.
func (s *OperationalSessionService) Open(ctx context.Context, command OpenSessionCommand) (result domain.OperationalSession, err error) {
	if command.SessionID == "" || command.MovementID == "" || command.CashAccountID == "" || command.ActorID == "" {
		return domain.OperationalSession{}, ErrInvalidSession
	}
	if command.PhysicalAmountRp < 0 {
		return domain.OperationalSession{}, ErrInvalidSession
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		// The publication row is the one row every write path already takes,
		// so reusing it serialises shift opening without a new lock object.
		if err := s.repository.LockPublication(ctx); err != nil {
			return err
		}
		open, err := s.repository.OpenSession(ctx)
		if err != nil {
			return err
		}
		if open != nil {
			// Retry of the same open is not an error; a different one is.
			if open.ID == command.SessionID {
				result = *open
				return nil
			}
			return ErrSessionAlreadyOpen
		}
		existing, err := s.repository.SessionByID(ctx, command.SessionID)
		if err != nil {
			return err
		}
		if existing != nil {
			return ErrSessionAlreadyOpen
		}
		session := domain.OperationalSession{
			ID: command.SessionID, CashAccountID: command.CashAccountID,
			PhysicalAmountRp: command.PhysicalAmountRp, DifferenceReason: command.DifferenceReason,
			Status: domain.ActiveAccepting, OpenedAt: command.At.UTC(), Version: 1,
		}
		if err := s.repository.SaveSession(ctx, session); err != nil {
			return err
		}
		if command.PhysicalAmountRp > 0 {
			if err := s.repository.SaveOpeningMovement(ctx, domain.CashMovement{
				ID: command.MovementID, AccountID: command.CashAccountID, SessionID: command.SessionID,
				Direction: "in", AmountRp: command.PhysicalAmountRp, Kind: "opening",
				Reason: "modal awal", RecordedBy: command.ActorID, Role: command.ActorRole,
				OccurredAt: command.At.UTC(), CreatedAt: command.At.UTC(),
			}); err != nil {
				return err
			}
		}
		result = session
		return nil
	})
	return result, err
}

// StopAccepting closes the door to new orders while the kitchen finishes what
// it already owes.
func (s *OperationalSessionService) StopAccepting(ctx context.Context, sessionID string, expectedVersion int64, at time.Time) (domain.OperationalSession, error) {
	return s.transition(ctx, sessionID, domain.ActiveAccepting, domain.StoppedAccepting, expectedVersion, at, nil)
}

// ResumeAccepting reopens ordering after a stop (FR80). Only a stopped shift
// can resume; pending_close and closed stay final.
func (s *OperationalSessionService) ResumeAccepting(ctx context.Context, sessionID string, expectedVersion int64, at time.Time) (domain.OperationalSession, error) {
	return s.transition(ctx, sessionID, domain.StoppedAccepting, domain.ActiveAccepting, expectedVersion, at, nil)
}

// ReserveDecision is one untaken reserve the cashier decided about at closing.
type ReserveDecision struct {
	OrderID  string `json:"order_id"`
	Reason   string `json:"reason"`
	RefundID string `json:"refund_id"`
}

// Close checks the barriers inside the session row lock, so REST and sync
// share one rule and no order can slip in between check and close. Every
// untaken reserve must carry a decision: what the kitchen never made is
// refunded as pending_return, what was made but never picked up is forfeited,
// and closing itself never marks a refund done (Obsidian: Reserve tidak diambil).
func (s *OperationalSessionService) Close(ctx context.Context, sessionID string, expectedVersion int64, finalCountID string, decisions []ReserveDecision, actorID string, at time.Time) (result domain.OperationalSession, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		session, err := s.repository.SessionByID(ctx, sessionID)
		if err != nil {
			return err
		}
		if session == nil {
			return ErrNoOpenSession
		}
		if session.Status == domain.Closed {
			result = *session
			return nil
		}
		if session.Status != domain.StoppedAccepting || session.Version != expectedVersion {
			return ErrInvalidSession
		}
		if n, err := s.repository.UnsettledCount(ctx, sessionID); err != nil {
			return err
		} else if n > 0 {
			return ErrClosingBlocked
		}
		if ok, err := s.repository.HasFinalCount(ctx, sessionID, finalCountID); err != nil {
			return err
		} else if !ok {
			return ErrFinalCountRequired
		}
		reserves, err := s.repository.UntakenReserves(ctx, sessionID)
		if err != nil {
			return err
		}
		decided := map[string]ReserveDecision{}
		for _, d := range decisions {
			if d.OrderID == "" || d.Reason == "" {
				return ErrInvalidSession
			}
			decided[d.OrderID] = d
		}
		for _, reserve := range reserves {
			d, ok := decided[reserve.ID]
			if !ok {
				return ErrReserveUndecided
			}
			if err := s.repository.CancelUntakenReserve(ctx, reserve, d.Reason, d.RefundID, actorID, at); err != nil {
				return err
			}
		}
		updated, err := s.repository.UpdateSessionStatus(ctx, sessionID, domain.Closed, expectedVersion, at.UTC())
		if err != nil {
			return err
		}
		result = updated
		return nil
	})
	return result, err
}

func (s *OperationalSessionService) transition(ctx context.Context, sessionID string, from, to domain.SessionStatus, expectedVersion int64, at time.Time, guard func(context.Context) error) (result domain.OperationalSession, err error) {
	if sessionID == "" {
		return domain.OperationalSession{}, ErrInvalidSession
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		session, err := s.repository.SessionByID(ctx, sessionID)
		if err != nil {
			return err
		}
		if session == nil {
			return ErrNoOpenSession
		}
		// Reaching the target state again is a retry, not a conflict; the
		// tablet may have lost the response and resent the same request.
		if session.Status == to {
			result = *session
			return nil
		}
		if session.Status != from || session.Version != expectedVersion {
			return ErrInvalidSession
		}
		if guard != nil {
			if err := guard(ctx); err != nil {
				return err
			}
		}
		updated, err := s.repository.UpdateSessionStatus(ctx, sessionID, to, expectedVersion, at.UTC())
		if err != nil {
			return err
		}
		result = updated
		return nil
	})
	return result, err
}

// ByID reads one shift, open or closed, for history and export screens.
func (s *OperationalSessionService) ByID(ctx context.Context, sessionID string) (result domain.OperationalSession, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		session, err := s.repository.SessionByID(ctx, sessionID)
		if err != nil {
			return err
		}
		if session == nil {
			return ErrNoOpenSession
		}
		result = *session
		return nil
	})
	return result, err
}

func (s *OperationalSessionService) Current(ctx context.Context) (result *domain.OperationalSession, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		open, err := s.repository.OpenSession(ctx)
		if err != nil {
			return err
		}
		if open == nil {
			return ErrNoOpenSession
		}
		result = open
		return nil
	})
	return result, err
}
