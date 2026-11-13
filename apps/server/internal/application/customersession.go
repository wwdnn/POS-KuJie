package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrSessionNotFound  = errors.New("customer session not found")
	ErrCheckoutExpired  = errors.New("checkout deadline passed")
	ErrNotAwaitingClaim = errors.New("order is not awaiting payment")
	ErrTableNotFound    = errors.New("table not found")
)

// CustomerSessionDuration bounds how long one scan of a table QR stays usable.
// It outlives a normal visit but not a day, so a phone left behind cannot
// order on the next guest's table.
const CustomerSessionDuration = 6 * time.Hour

type CustomerSession struct {
	ID        string `json:"session_id"`
	TableID   string `json:"table_id"`
	Token     string `json:"-"`
	CSRFToken string `json:"-"`
}

type CustomerSessionRepository interface {
	TableExists(ctx context.Context, tableID string) (bool, error)
	SaveSession(ctx context.Context, id, tableID string, tokenHash []byte, createdAt, expiresAt time.Time) error
	SessionByID(ctx context.Context, id string, now time.Time) (CustomerSession, error)
	SessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (CustomerSession, error)
	LockOrderForClaim(ctx context.Context, orderID string) (*domain.Order, error)
	MarkAwaitingVerification(ctx context.Context, orderID string, expectedVersion int64) (int64, error)
	MarkExpired(ctx context.Context, orderID string, accessUntil time.Time, expectedVersion int64) (int64, error)
}

type CustomerSessionService struct {
	transactions TransactionRunner
	repository   CustomerSessionRepository
}

func NewCustomerSessionService(transactions TransactionRunner, repository CustomerSessionRepository) *CustomerSessionService {
	return &CustomerSessionService{transactions: transactions, repository: repository}
}

// HashToken is the only form a session token takes at rest. A database dump
// must not hand anyone a working session.
func HashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// CSRFTokenFor derives the CSRF token from the session token, so nothing extra
// is stored and a database dump still yields neither value.
func CSRFTokenFor(token string) string {
	sum := sha256.Sum256([]byte("csrf:" + token))
	return hex.EncodeToString(sum[:])
}

type NewCustomerSession struct {
	SessionID string
	TableID   string // "" only for a reserve session (FR84)
	Reserve   bool
	Token     string
	At        time.Time
}

func (s *CustomerSessionService) Create(ctx context.Context, command NewCustomerSession) (result CustomerSession, err error) {
	// FR84: a table QR names its table; the general reserve link names none and never gets one.
	if command.SessionID == "" || command.Token == "" || (command.TableID == "") != command.Reserve {
		return CustomerSession{}, ErrInvalidOrder
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if !command.Reserve {
			exists, err := s.repository.TableExists(ctx, command.TableID)
			if err != nil {
				return err
			}
			if !exists {
				return ErrTableNotFound
			}
		}
		at := command.At.UTC()
		if err := s.repository.SaveSession(ctx, command.SessionID, command.TableID,
			HashToken(command.Token), at, at.Add(CustomerSessionDuration)); err != nil {
			return err
		}
		result = CustomerSession{ID: command.SessionID, TableID: command.TableID, Token: command.Token, CSRFToken: CSRFTokenFor(command.Token)}
		return nil
	})
	return result, err
}

func (s *CustomerSessionService) ByID(ctx context.Context, id string, now time.Time) (result CustomerSession, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		session, err := s.repository.SessionByID(ctx, id, now.UTC())
		if err != nil {
			return err
		}
		result = session
		return nil
	})
	return result, err
}

func (s *CustomerSessionService) ByToken(ctx context.Context, token string, now time.Time) (result CustomerSession, err error) {
	if token == "" {
		return CustomerSession{}, ErrSessionNotFound
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		session, err := s.repository.SessionByTokenHash(ctx, HashToken(token), now.UTC())
		if err != nil {
			return err
		}
		result = session
		result.CSRFToken = CSRFTokenFor(token)
		return nil
	})
	return result, err
}

// ClaimPaid is the guest pressing "I have paid". It only moves the order into
// the verification queue; the cashier still decides. An order claimed after
// its checkout deadline expires instead, because the QRIS amount shown to the
// guest is no longer the one the cashier will see.
func (s *CustomerSessionService) ClaimPaid(ctx context.Context, orderID string, now time.Time) (result domain.Order, err error) {
	// The expiry is a real write, so it must not ride out on an error return:
	// returning an error rolls the transaction back and the order would stay
	// awaiting payment forever. Commit the expiry, then report it.
	expired := false
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrderForClaim(ctx, orderID)
		if err != nil {
			return err
		}
		// Claiming twice is a double tap, not an error.
		if order.Status == domain.OrderAwaitingVerification {
			result = *order
			return nil
		}
		if order.Status != domain.OrderAwaitingPayment {
			return ErrNotAwaitingClaim
		}
		if !order.Checkout.DeadlineAt.IsZero() && now.After(order.Checkout.DeadlineAt) {
			version, err := s.repository.MarkExpired(ctx, orderID, now.Add(AccessDuration), order.Version)
			if err != nil {
				return err
			}
			order.Status = domain.OrderExpired
			order.AccessUntil = now.Add(AccessDuration)
			order.Version = version
			result = *order
			expired = true
			return nil
		}
		version, err := s.repository.MarkAwaitingVerification(ctx, orderID, order.Version)
		if err != nil {
			return err
		}
		order.Status = domain.OrderAwaitingVerification
		order.Version = version
		result = *order
		return nil
	})
	if err == nil && expired {
		return result, ErrCheckoutExpired
	}
	return result, err
}
