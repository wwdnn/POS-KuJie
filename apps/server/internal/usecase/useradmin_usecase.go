package usecase

import (
	"context"
	"errors"
	"regexp"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"github.com/thekujie/server/internal/repository"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,49}$`)

const (
	minPasswordLength = 8
	// bcrypt ignores everything after 72 bytes, so a longer password would
	// silently match on its prefix alone.
	maxPasswordBytes = 72
)

type UserAdminUseCase struct {
	DB                  *gorm.DB
	Log                 *logrus.Logger
	Validate            *validator.Validate
	UserAdminRepository *repository.UserAdminRepository
	AuthRepository      *repository.AuthRepository
}

func NewUserAdminUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate,
	userAdminRepository *repository.UserAdminRepository, authRepository *repository.AuthRepository) *UserAdminUseCase {
	return &UserAdminUseCase{DB: db, Log: logger, Validate: validate, UserAdminRepository: userAdminRepository, AuthRepository: authRepository}
}

func validPassword(p string) bool { return len(p) >= minPasswordLength && len(p) <= maxPasswordBytes }
func validRole(r string) bool     { return r == string(domain.Admin) || r == string(domain.Cashier) }
func validName(n string) bool     { return n != "" && len(n) <= 100 }

func (c *UserAdminUseCase) fail(err error, what string) error {
	c.Log.WithError(err).Error(what)
	return model.ProblemInternal("Terjadi kesalahan", "Coba lagi.")
}

// Create adds a user. The id comes from the caller so a resent request is
// recognised: same id and same content returns the stored user and created=false.
func (c *UserAdminUseCase) Create(ctx context.Context, request *model.CreateUserRequest) (*model.StaffUserResponse, bool, error) {
	if request.ID == "" || len(request.ID) > 64 || !usernamePattern.MatchString(request.Username) ||
		!validName(request.Name) || !validRole(request.Role) || !validPassword(request.Password) {
		return nil, false, model.ProblemInvalidUser()
	}
	// Hash before taking the lock: bcrypt is deliberately slow and must not
	// hold up every other user write.
	hash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, false, c.fail(err, "error hashing password")
	}

	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()

	if err := c.UserAdminRepository.LockUsers(tx); err != nil {
		return nil, false, c.fail(err, "error locking users")
	}
	existing, err := c.UserAdminRepository.FindForUpdate(tx, request.ID)
	if err != nil {
		return nil, false, c.fail(err, "error finding user")
	}
	if existing != nil {
		if existing.Username == request.Username && existing.Name == request.Name && existing.Role == request.Role &&
			bcrypt.CompareHashAndPassword([]byte(existing.PasswordHash), []byte(request.Password)) == nil {
			return converter.StaffUserToResponse(existing), false, nil
		}
		return nil, false, model.ProblemUsernameTaken()
	}
	user := &entity.StaffUser{ID: request.ID, Username: request.Username, Name: request.Name,
		Role: request.Role, PasswordHash: string(hash), Active: true}
	if err := c.UserAdminRepository.Create(tx, user); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			return nil, false, model.ProblemUsernameTaken()
		}
		return nil, false, c.fail(err, "error creating user")
	}
	if err := c.UserAdminRepository.Audit(tx, request.ActorID, request.ActorRole, "user.create", request.ID); err != nil {
		return nil, false, c.fail(err, "error auditing user")
	}
	if err := tx.Commit().Error; err != nil {
		return nil, false, c.fail(err, "error committing user")
	}
	return converter.StaffUserToResponse(user), true, nil
}

// Update changes name, role, or active. Deactivating ends every session of
// that person at once. Nobody is deleted: history keeps pointing at them.
func (c *UserAdminUseCase) Update(ctx context.Context, request *model.UpdateUserRequest) (*model.StaffUserResponse, error) {
	if request.ID == "" || (request.Name == nil && request.Role == nil && request.Active == nil) ||
		(request.Name != nil && !validName(*request.Name)) || (request.Role != nil && !validRole(*request.Role)) {
		return nil, model.ProblemInvalidUser()
	}
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()

	if err := c.UserAdminRepository.LockUsers(tx); err != nil {
		return nil, c.fail(err, "error locking users")
	}
	user, err := c.UserAdminRepository.FindForUpdate(tx, request.ID)
	if err != nil {
		return nil, c.fail(err, "error finding user")
	}
	if user == nil {
		return nil, model.ProblemUserNotFound()
	}
	wasAdmin := user.Role == string(domain.Admin) && user.Active
	if request.Name != nil {
		user.Name = *request.Name
	}
	if request.Role != nil {
		user.Role = *request.Role
	}
	if request.Active != nil {
		user.Active = *request.Active
	}
	stillAdmin := user.Role == string(domain.Admin) && user.Active
	if request.ID == request.ActorID && (!user.Active || user.Role != string(domain.Admin)) {
		return nil, model.ProblemSelfLockout()
	}
	if wasAdmin && !stillAdmin {
		n, err := c.UserAdminRepository.CountActiveAdmins(tx)
		if err != nil {
			return nil, c.fail(err, "error counting admins")
		}
		if n <= 1 {
			return nil, model.ProblemLastAdmin()
		}
	}
	if err := c.UserAdminRepository.UpdateProfile(tx, user); err != nil {
		return nil, c.fail(err, "error updating user")
	}
	if !user.Active {
		if err := c.AuthRepository.RevokeForUser(tx, user.ID, request.At.UTC()); err != nil {
			return nil, c.fail(err, "error revoking sessions")
		}
	}
	if err := c.UserAdminRepository.Audit(tx, request.ActorID, request.ActorRole, "user.update", request.ID); err != nil {
		return nil, c.fail(err, "error auditing user")
	}
	if err := tx.Commit().Error; err != nil {
		return nil, c.fail(err, "error committing user")
	}
	return converter.StaffUserToResponse(user), nil
}

// ResetPassword replaces the password and ends all of that user's sessions, so
// whoever held the old password is logged out. A lockout is lifted too.
func (c *UserAdminUseCase) ResetPassword(ctx context.Context, request *model.ResetPasswordRequest) error {
	if request.ID == "" || !validPassword(request.Password) {
		return model.ProblemInvalidUser()
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(request.Password), bcrypt.DefaultCost)
	if err != nil {
		return c.fail(err, "error hashing password")
	}
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()

	if err := c.UserAdminRepository.LockUsers(tx); err != nil {
		return c.fail(err, "error locking users")
	}
	user, err := c.UserAdminRepository.FindForUpdate(tx, request.ID)
	if err != nil {
		return c.fail(err, "error finding user")
	}
	if user == nil {
		return model.ProblemUserNotFound()
	}
	if err := c.UserAdminRepository.SetPasswordHash(tx, request.ID, string(hash)); err != nil {
		return c.fail(err, "error setting password")
	}
	if err := c.AuthRepository.RevokeForUser(tx, request.ID, request.At.UTC()); err != nil {
		return c.fail(err, "error revoking sessions")
	}
	if err := c.AuthRepository.ClearAttempt(tx, user.Username); err != nil {
		return c.fail(err, "error clearing login lock")
	}
	if err := c.UserAdminRepository.Audit(tx, request.ActorID, request.ActorRole, "user.reset_password", request.ID); err != nil {
		return c.fail(err, "error auditing user")
	}
	if err := tx.Commit().Error; err != nil {
		return c.fail(err, "error committing password")
	}
	return nil
}

func (c *UserAdminUseCase) List(ctx context.Context) ([]model.StaffUserResponse, error) {
	users, err := c.UserAdminRepository.List(c.DB.WithContext(ctx))
	if err != nil {
		return nil, c.fail(err, "error listing users")
	}
	out := make([]model.StaffUserResponse, 0, len(users))
	for i := range users {
		out = append(out, *converter.StaffUserToResponse(&users[i]))
	}
	return out, nil
}
