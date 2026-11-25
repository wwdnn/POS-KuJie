package repository

import (
	"errors"
	"time"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type UserAdminRepository struct {
	Repository[entity.StaffUser]
}

func NewUserAdminRepository() *UserAdminRepository { return &UserAdminRepository{} }

// One lock for all user writes: two admins could otherwise remove each other.
func (r *UserAdminRepository) LockUsers(tx *gorm.DB) error {
	return tx.Exec(`select pg_advisory_xact_lock(hashtext('staff_users'))`).Error
}

func (r *UserAdminRepository) FindForUpdate(tx *gorm.DB, id string) (*entity.StaffUser, error) {
	var user entity.StaffUser

	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &user, err
}

func (r *UserAdminRepository) UpdateProfile(tx *gorm.DB, u *entity.StaffUser) error {
	return tx.Model(&entity.StaffUser{}).Where("id = ?", u.ID).
		Updates(map[string]any{"name": u.Name, "role": u.Role, "active": u.Active, "updated_at": time.Now()}).Error
}

func (r *UserAdminRepository) SetPasswordHash(tx *gorm.DB, id, hash string) error {
	return tx.Model(&entity.StaffUser{}).Where("id = ?", id).
		Updates(map[string]any{"password_hash": hash, "updated_at": time.Now()}).Error
}

func (r *UserAdminRepository) CountActiveAdmins(tx *gorm.DB) (int64, error) {
	var n int64
	err := tx.Model(&entity.StaffUser{}).Where("role = ? AND active", "admin").Count(&n).Error
	return n, err
}

func (r *UserAdminRepository) List(tx *gorm.DB) ([]entity.StaffUser, error) {
	users := make([]entity.StaffUser, 0, 8)
	err := tx.Select("id", "username", "name", "role", "active").Order("username").Find(&users).Error
	return users, err
}

func (r *UserAdminRepository) Audit(tx *gorm.DB, actorID, actorRole, action, userID string) error {
	return tx.Create(&entity.AuditLog{
		ActorID: actorID, ActorRole: actorRole, Action: action,
		EntityType: "user", EntityID: userID, Metadata: "{}",
	}).Error
}
