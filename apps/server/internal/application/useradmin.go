package application

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/thekujie/server/internal/domain"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidUser    = errors.New("invalid user")
	ErrUserNotFound   = errors.New("user not found")
	ErrUsernameTaken  = errors.New("username already used")
	ErrUserIDConflict = errors.New("user id reused with different content")
	ErrDuplicateUser  = errors.New("user already created")
	ErrSelfLockout    = errors.New("admin cannot deactivate or demote self")
	ErrLastAdmin      = errors.New("at least one active admin must remain")
	usernamePattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,49}$`)
)

const (
	minPasswordLength = 8
	// bcrypt ignores everything after 72 bytes, so a longer password would
	// silently match on its prefix alone.
	maxPasswordBytes = 72
)

type UserAdminRepository interface {
	// LockUsers serialises every user write. Last-admin and self-lockout rules
	// read other rows, so without one lock two admins could remove each other.
	LockUsers(ctx context.Context) error
	UserByID(ctx context.Context, id string) (*domain.StaffUser, error)
	InsertUser(ctx context.Context, user domain.StaffUser) error
	UpdateUser(ctx context.Context, user domain.StaffUser) error
	SetPasswordHash(ctx context.Context, id, hash string) error
	ActiveAdmins(ctx context.Context) (int, error)
	RevokeUserSessions(ctx context.Context, id string, at time.Time) error
	ClearLoginLock(ctx context.Context, username string) error
	ListUsers(ctx context.Context) ([]domain.StaffUser, error)
	Audit(ctx context.Context, actorID, actorRole, action, userID string) error
}

type UserAdminService struct {
	transactions TransactionRunner
	repository   UserAdminRepository
}

func NewUserAdminService(transactions TransactionRunner, repository UserAdminRepository) *UserAdminService {
	return &UserAdminService{transactions: transactions, repository: repository}
}

type CreateUserCommand struct {
	ID, Username, Name, Password string
	Role                         domain.Role
	ActorID, ActorRole           string
}

type UpdateUserCommand struct {
	ID                 string
	Name               *string
	Role               *domain.Role
	Active             *bool
	ActorID, ActorRole string
	At                 time.Time
}

type ResetPasswordCommand struct {
	ID, Password       string
	ActorID, ActorRole string
	At                 time.Time
}

func validPassword(p string) bool  { return len(p) >= minPasswordLength && len(p) <= maxPasswordBytes }
func validRole(r domain.Role) bool { return r == domain.Admin || r == domain.Cashier }
func validName(n string) bool      { return n != "" && len(n) <= 100 }

// Create adds a user. The id comes from the caller so a resent request is
// recognised: same id and same content returns ErrDuplicateUser.
func (s *UserAdminService) Create(ctx context.Context, c CreateUserCommand) (result domain.StaffUser, err error) {
	if c.ID == "" || len(c.ID) > 64 || !usernamePattern.MatchString(c.Username) || !validName(c.Name) || !validRole(c.Role) || !validPassword(c.Password) {
		return domain.StaffUser{}, ErrInvalidUser
	}
	// Hash before taking the lock: bcrypt is deliberately slow and must not
	// hold up every other user write.
	hash, err := bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
	if err != nil {
		return domain.StaffUser{}, err
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repository.LockUsers(ctx); err != nil {
			return err
		}
		if existing, err := s.repository.UserByID(ctx, c.ID); err != nil {
			return err
		} else if existing != nil {
			result = *existing
			if existing.Username == c.Username && existing.Name == c.Name && existing.Role == c.Role &&
				bcrypt.CompareHashAndPassword([]byte(existing.PasswordHash), []byte(c.Password)) == nil {
				return ErrDuplicateUser
			}
			return ErrUserIDConflict
		}
		user := domain.StaffUser{ID: c.ID, Username: c.Username, Name: c.Name, Role: c.Role, PasswordHash: string(hash), Active: true}
		if err := s.repository.InsertUser(ctx, user); err != nil {
			return err
		}
		result = user
		return s.repository.Audit(ctx, c.ActorID, c.ActorRole, "user.create", c.ID)
	})
	if errors.Is(err, ErrUserIDConflict) {
		result = domain.StaffUser{}
	}
	return result, err
}

// Update changes name, role, or active. Deactivating ends every session of
// that person at once. Nobody is deleted: history keeps pointing at them.
func (s *UserAdminService) Update(ctx context.Context, c UpdateUserCommand) (result domain.StaffUser, err error) {
	if c.ID == "" || (c.Name == nil && c.Role == nil && c.Active == nil) ||
		(c.Name != nil && !validName(*c.Name)) || (c.Role != nil && !validRole(*c.Role)) {
		return domain.StaffUser{}, ErrInvalidUser
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repository.LockUsers(ctx); err != nil {
			return err
		}
		user, err := s.repository.UserByID(ctx, c.ID)
		if err != nil {
			return err
		}
		if user == nil {
			return ErrUserNotFound
		}
		wasAdmin := user.Role == domain.Admin && user.Active
		if c.Name != nil {
			user.Name = *c.Name
		}
		if c.Role != nil {
			user.Role = *c.Role
		}
		if c.Active != nil {
			user.Active = *c.Active
		}
		stillAdmin := user.Role == domain.Admin && user.Active
		if c.ID == c.ActorID && (!user.Active || user.Role != domain.Admin) {
			return ErrSelfLockout
		}
		if wasAdmin && !stillAdmin {
			n, err := s.repository.ActiveAdmins(ctx)
			if err != nil {
				return err
			}
			if n <= 1 {
				return ErrLastAdmin
			}
		}
		if err := s.repository.UpdateUser(ctx, *user); err != nil {
			return err
		}
		if !user.Active {
			if err := s.repository.RevokeUserSessions(ctx, user.ID, c.At.UTC()); err != nil {
				return err
			}
		}
		result = *user
		return s.repository.Audit(ctx, c.ActorID, c.ActorRole, "user.update", c.ID)
	})
	return result, err
}

// ResetPassword replaces the password and ends all of that user's sessions,
// so whoever held the old password is logged out. A lockout is lifted too.
func (s *UserAdminService) ResetPassword(ctx context.Context, c ResetPasswordCommand) error {
	if c.ID == "" || !validPassword(c.Password) {
		return ErrInvalidUser
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(c.Password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repository.LockUsers(ctx); err != nil {
			return err
		}
		user, err := s.repository.UserByID(ctx, c.ID)
		if err != nil {
			return err
		}
		if user == nil {
			return ErrUserNotFound
		}
		if err := s.repository.SetPasswordHash(ctx, c.ID, string(hash)); err != nil {
			return err
		}
		if err := s.repository.RevokeUserSessions(ctx, c.ID, c.At.UTC()); err != nil {
			return err
		}
		if err := s.repository.ClearLoginLock(ctx, user.Username); err != nil {
			return err
		}
		return s.repository.Audit(ctx, c.ActorID, c.ActorRole, "user.reset_password", c.ID)
	})
}

func (s *UserAdminService) List(ctx context.Context) (result []domain.StaffUser, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.ListUsers(ctx)
		return err
	})
	return result, err
}
