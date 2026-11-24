package repository

import (
	"errors"
	"time"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// AuthRepository covers staff sessions and the login-attempt counter.
type AuthRepository struct {
	Repository[entity.StaffSession]
}

func NewAuthRepository() *AuthRepository { return &AuthRepository{} }

// LockAttempt creates the counter row up front and holds its row lock until the
// transaction ends, so two parallel guesses against one username cannot each
// read zero failures and both escape the lockout.
func (r *AuthRepository) LockAttempt(tx *gorm.DB, username string) (*entity.LoginAttempt, error) {
	attempt := &entity.LoginAttempt{Username: username}
	err := tx.Clauses(
		clause.OnConflict{Columns: []clause.Column{{Name: "username"}}, DoUpdates: clause.AssignmentColumns([]string{"username"})},
		clause.Returning{},
	).Create(attempt).Error
	return attempt, err
}

func (r *AuthRepository) SaveAttempt(tx *gorm.DB, username string, failures int, lockedUntil *time.Time) error {
	return tx.Model(&entity.LoginAttempt{}).Where("username = ?", username).
		Updates(map[string]any{"failures": failures, "locked_until": lockedUntil, "updated_at": time.Now()}).Error
}

func (r *AuthRepository) ClearAttempt(tx *gorm.DB, username string) error {
	return tx.Where("username = ?", username).Delete(&entity.LoginAttempt{}).Error
}

// FindUserByUsername answers nil, nil for an unknown username.
func (r *AuthRepository) FindUserByUsername(tx *gorm.DB, username string) (*entity.StaffUser, error) {
	var user entity.StaffUser
	err := tx.Where("username = ?", username).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &user, err
}

func (r *AuthRepository) SaveSession(tx *gorm.DB, session *entity.StaffSession) error {
	return tx.Omit(clause.Associations).Create(session).Error
}

// FindSessionByTokenHash answers nil, nil for an unknown or revoked session.
func (r *AuthRepository) FindSessionByTokenHash(tx *gorm.DB, tokenHash []byte) (*entity.StaffSession, error) {
	var session entity.StaffSession
	err := tx.Joins("User").
		Where("staff_sessions.token_hash = ? AND staff_sessions.revoked_at IS NULL", tokenHash).
		Take(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &session, err
}

func (r *AuthRepository) TouchSession(tx *gorm.DB, sessionID string, at time.Time) error {
	return tx.Model(&entity.StaffSession{}).Where("id = ?", sessionID).Update("last_seen_at", at).Error
}

func (r *AuthRepository) RevokeByTokenHash(tx *gorm.DB, tokenHash []byte, at time.Time) error {
	return tx.Model(&entity.StaffSession{}).Where("token_hash = ? AND revoked_at IS NULL", tokenHash).
		Update("revoked_at", at).Error
}

func (r *AuthRepository) RevokeForUser(tx *gorm.DB, userID string, at time.Time) error {
	return tx.Model(&entity.StaffSession{}).Where("user_id = ? AND revoked_at IS NULL", userID).
		Update("revoked_at", at).Error
}
