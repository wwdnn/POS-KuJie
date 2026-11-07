package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrAccountLocked      = errors.New("account temporarily locked")
	ErrSessionInvalid     = errors.New("staff session invalid")
)

// Shift-length limits. Idle logout protects a tablet left on the counter; the
// absolute limit makes sure a token cannot outlive the day it was issued even
// if someone keeps it warm.
const (
	StaffIdleTimeout     = 30 * time.Minute
	StaffAbsoluteTimeout = 8 * time.Hour
	MaxLoginFailures     = 5
	LoginLockout         = 5 * time.Minute
)

type StaffSession struct {
	ID         string
	UserID     string
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

type AuthRepository interface {
	LockAttempt(ctx context.Context, username string) (failures int, lockedUntil time.Time, err error)
	SaveAttempt(ctx context.Context, username string, failures int, lockedUntil time.Time) error
	ClearAttempt(ctx context.Context, username string) error
	UserByUsername(ctx context.Context, username string) (*domain.StaffUser, error)
	SaveStaffSession(ctx context.Context, session StaffSession, tokenHash []byte, deviceID string) error
	SessionByTokenHash(ctx context.Context, tokenHash []byte) (*StaffSession, *domain.StaffUser, error)
	TouchSession(ctx context.Context, sessionID string, at time.Time) error
	RevokeSessionByTokenHash(ctx context.Context, tokenHash []byte, at time.Time) error
	RevokeSessionsForUser(ctx context.Context, userID string, at time.Time) error
}

type AuthService struct {
	transactions TransactionRunner
	repository   AuthRepository
}

func NewAuthService(transactions TransactionRunner, repository AuthRepository) *AuthService {
	return &AuthService{transactions: transactions, repository: repository}
}

type LoginCommand struct {
	SessionID string
	Username  string
	Password  string
	Token     string
	DeviceID  string
	At        time.Time
}

// Login answers with one error for every wrong attempt, whether the account is
// missing, disabled, or the password is wrong, so a guessing attacker learns
// nothing about which usernames exist.
func (s *AuthService) Login(ctx context.Context, command LoginCommand) (result domain.StaffUser, err error) {
	if command.SessionID == "" || command.Username == "" || command.Token == "" {
		return domain.StaffUser{}, ErrInvalidCredentials
	}
	now := command.At.UTC()
	// Counting a failed attempt is itself a write. Returning the rejection
	// from inside the transaction would roll that count back, and the lockout
	// would never trigger no matter how many guesses arrive. Commit the
	// count, then report the rejection.
	var rejection error
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		rejection = nil
		failures, lockedUntil, err := s.repository.LockAttempt(ctx, command.Username)
		if err != nil {
			return err
		}
		if now.Before(lockedUntil) {
			rejection = ErrAccountLocked
			return nil
		}
		user, err := s.repository.UserByUsername(ctx, command.Username)
		if err != nil {
			return err
		}
		ok := user != nil && user.Active &&
			bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(command.Password)) == nil
		if !ok {
			failures++
			locked := time.Time{}
			if failures >= MaxLoginFailures {
				failures = 0
				locked = now.Add(LoginLockout)
			}
			if err := s.repository.SaveAttempt(ctx, command.Username, failures, locked); err != nil {
				return err
			}
			rejection = ErrInvalidCredentials
			return nil
		}
		if err := s.repository.ClearAttempt(ctx, command.Username); err != nil {
			return err
		}
		session := StaffSession{
			ID: command.SessionID, UserID: user.ID, LastSeenAt: now,
			ExpiresAt: now.Add(StaffAbsoluteTimeout),
		}
		if err := s.repository.SaveStaffSession(ctx, session, HashToken(command.Token), command.DeviceID); err != nil {
			return err
		}
		result = *user
		return nil
	})
	if err == nil && rejection != nil {
		return domain.StaffUser{}, rejection
	}
	return result, err
}

// Authenticate is called on every staff request, so it both checks the
// session and renews the idle clock in one trip.
func (s *AuthService) Authenticate(ctx context.Context, token string, now time.Time) (result domain.StaffUser, err error) {
	if token == "" {
		return domain.StaffUser{}, ErrSessionInvalid
	}
	now = now.UTC()
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		session, user, err := s.repository.SessionByTokenHash(ctx, HashToken(token))
		if err != nil {
			return err
		}
		if session == nil || user == nil || !user.Active {
			return ErrSessionInvalid
		}
		if now.After(session.ExpiresAt) || now.Sub(session.LastSeenAt) > StaffIdleTimeout {
			// Expiring on read means a tablet that sat idle cannot be woken
			// up by simply keeping the token around.
			if err := s.repository.RevokeSessionByTokenHash(ctx, HashToken(token), now); err != nil {
				return err
			}
			return ErrSessionInvalid
		}
		if err := s.repository.TouchSession(ctx, session.ID, now); err != nil {
			return err
		}
		result = *user
		return nil
	})
	return result, err
}

func (s *AuthService) Logout(ctx context.Context, token string, now time.Time) error {
	if token == "" {
		return nil
	}
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		return s.repository.RevokeSessionByTokenHash(ctx, HashToken(token), now.UTC())
	})
}

// RevokeUser ends every session of one person at once: disabling an account
// must not leave a tablet still logged in somewhere.
func (s *AuthService) RevokeUser(ctx context.Context, userID string, now time.Time) error {
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		return s.repository.RevokeSessionsForUser(ctx, userID, now.UTC())
	})
}
