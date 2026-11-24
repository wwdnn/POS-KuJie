package usecase

import (
	"context"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"github.com/thekujie/server/internal/repository"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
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

type AuthUseCase struct {
	DB             *gorm.DB
	Log            *logrus.Logger
	Validate       *validator.Validate
	AuthRepository *repository.AuthRepository
}

func NewAuthUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate, authRepository *repository.AuthRepository) *AuthUseCase {
	return &AuthUseCase{DB: db, Log: logger, Validate: validate, AuthRepository: authRepository}
}

// ValidateLogin is separate so the controller can reject a malformed body
// before it spends a rate-limit slot.
func (c *AuthUseCase) ValidateLogin(request *model.LoginRequest) *model.Problem {
	if err := c.Validate.Struct(request); err != nil {
		return model.ProblemInvalidInput("Username dan kata sandi wajib diisi.")
	}
	return nil
}

// Login answers with one error for every wrong attempt, whether the account is
// missing, disabled, or the password is wrong, so a guessing attacker learns
// nothing about which usernames exist.
func (c *AuthUseCase) Login(ctx context.Context, request *model.LoginRequest) (*model.LoginResponse, error) {
	if p := c.ValidateLogin(request); p != nil {
		return nil, p
	}
	now := request.At.UTC()
	token := randomToken()

	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()

	// Counting a failed attempt is itself a write. Rolling back on rejection
	// would undo that count and the lockout would never trigger, so the
	// transaction is committed first and the rejection reported after.
	rejection, user, err := c.attempt(tx, request, now, token)
	if err != nil {
		c.Log.WithError(err).Error("error logging in")
		return nil, model.ProblemInternal("Kesalahan server", "Login tidak dapat diproses.")
	}
	if err := tx.Commit().Error; err != nil {
		c.Log.WithError(err).Error("error committing login")
		return nil, model.ProblemInternal("Kesalahan server", "Login tidak dapat diproses.")
	}
	if rejection != nil {
		return nil, rejection
	}
	return &model.LoginResponse{Token: token, User: converter.StaffUserToResponse(user)}, nil
}

func (c *AuthUseCase) attempt(tx *gorm.DB, request *model.LoginRequest, now time.Time, token string) (*model.Problem, *entity.StaffUser, error) {
	attempt, err := c.AuthRepository.LockAttempt(tx, request.Username)
	if err != nil {
		return nil, nil, err
	}
	if attempt.LockedUntil != nil && now.Before(*attempt.LockedUntil) {
		return model.ProblemRateLimited(), nil, nil
	}
	user, err := c.AuthRepository.FindUserByUsername(tx, request.Username)
	if err != nil {
		return nil, nil, err
	}
	ok := user != nil && user.Active &&
		bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(request.Password)) == nil
	if !ok {
		failures := attempt.Failures + 1
		var locked *time.Time
		if failures >= MaxLoginFailures {
			failures = 0
			until := now.Add(LoginLockout)
			locked = &until
		}
		if err := c.AuthRepository.SaveAttempt(tx, request.Username, failures, locked); err != nil {
			return nil, nil, err
		}
		return model.ProblemInvalidCredentials(), nil, nil
	}
	if err := c.AuthRepository.ClearAttempt(tx, request.Username); err != nil {
		return nil, nil, err
	}
	session := &entity.StaffSession{
		ID: randomToken(), UserID: user.ID, TokenHash: HashToken(token),
		CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(StaffAbsoluteTimeout),
	}
	if request.DeviceID != "" {
		session.DeviceID = &request.DeviceID
	}
	if err := c.AuthRepository.SaveSession(tx, session); err != nil {
		return nil, nil, err
	}
	return nil, user, nil
}

// Authenticate is called on every staff request, so it both checks the
// session and renews the idle clock in one trip.
func (c *AuthUseCase) Authenticate(ctx context.Context, token string) (*model.Auth, error) {
	if token == "" {
		return nil, model.ProblemUnauthorized("Token tidak valid.")
	}
	now := time.Now().UTC()
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()

	session, err := c.AuthRepository.FindSessionByTokenHash(tx, HashToken(token))
	if err != nil {
		c.Log.WithError(err).Error("error finding staff session")
		return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibaca.")
	}
	if session == nil || !session.User.Active {
		return nil, model.ProblemUnauthorized("Token tidak valid.")
	}
	if now.After(session.ExpiresAt) || now.Sub(session.LastSeenAt) > StaffIdleTimeout {
		// Expiring on read means a tablet that sat idle cannot be woken up by
		// simply keeping the token around.
		if err := c.AuthRepository.RevokeByTokenHash(tx, HashToken(token), now); err != nil {
			c.Log.WithError(err).Error("error revoking expired staff session")
			return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibaca.")
		}
		if err := tx.Commit().Error; err != nil {
			return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibaca.")
		}
		return nil, model.ProblemUnauthorized("Token tidak valid.")
	}
	if err := c.AuthRepository.TouchSession(tx, session.ID, now); err != nil {
		c.Log.WithError(err).Error("error touching staff session")
		return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibaca.")
	}
	if err := tx.Commit().Error; err != nil {
		return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibaca.")
	}
	return converter.StaffUserToResponse(&session.User), nil
}

// Logout ends one device's session. Errors are logged, not surfaced: the
// client is leaving either way.
func (c *AuthUseCase) Logout(ctx context.Context, token string) {
	if token == "" {
		return
	}
	if err := c.AuthRepository.RevokeByTokenHash(c.DB.WithContext(ctx), HashToken(token), time.Now().UTC()); err != nil {
		c.Log.WithError(err).Error("error logging out")
	}
}
