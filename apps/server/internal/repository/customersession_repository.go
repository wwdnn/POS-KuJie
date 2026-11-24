package repository

import (
	"time"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
)

type CustomerSessionRepository struct {
	Repository[entity.CustomerSession]
}

func NewCustomerSessionRepository() *CustomerSessionRepository { return &CustomerSessionRepository{} }

// TableExists: cafe_tables has no entity until the catalog feature moves (T103).
func (r *CustomerSessionRepository) TableExists(tx *gorm.DB, tableID string) (bool, error) {
	var n int64
	err := tx.Table("cafe_tables").Where("id = ? AND active", tableID).Count(&n).Error
	return n > 0, err
}

// Both lookups filter on expiry and revocation in SQL rather than in Go, so no
// caller can forget the check and hand an expired session a live table.
func (r *CustomerSessionRepository) FindLive(tx *gorm.DB, s *entity.CustomerSession, id string, now time.Time) error {
	return tx.Where("id = ? AND revoked_at IS NULL AND expires_at > ?", id, now).Take(s).Error
}

func (r *CustomerSessionRepository) FindLiveByTokenHash(tx *gorm.DB, s *entity.CustomerSession, tokenHash []byte, now time.Time) error {
	return tx.Where("token_hash = ? AND revoked_at IS NULL AND expires_at > ?", tokenHash, now).Take(s).Error
}
