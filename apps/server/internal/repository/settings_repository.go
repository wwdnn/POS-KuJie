package repository

import (
	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
)

type SettingsRepository struct{}

func NewSettingsRepository() *SettingsRepository { return &SettingsRepository{} }

// Read is the lock-free read for hot paths such as the customer status poll.
func (r *SettingsRepository) Read(tx *gorm.DB) (entity.RoundingSettings, error) {
	var s entity.RoundingSettings
	err := tx.Raw(`select cash_rounding_mode,rounding_multiple_rp,takeaway_fee_rp,revision from cash_settings where id=true`).
		Row().Scan(&s.Mode, &s.MultipleRp, &s.TakeawayFeeRp, &s.Revision)
	return s, err
}

func (r *SettingsRepository) Lock(tx *gorm.DB) (entity.RoundingSettings, error) {
	var s entity.RoundingSettings
	err := tx.Raw(`select cash_rounding_mode,rounding_multiple_rp,takeaway_fee_rp,revision from cash_settings where id=true for update`).
		Row().Scan(&s.Mode, &s.MultipleRp, &s.TakeawayFeeRp, &s.Revision)
	return s, err
}

func (r *SettingsRepository) Save(tx *gorm.DB, s entity.RoundingSettings) error {
	return tx.Exec(`update cash_settings set cash_rounding_mode=?, rounding_multiple_rp=?, takeaway_fee_rp=?, revision=?, updated_at=now() where id=true`,
		s.Mode, s.MultipleRp, s.TakeawayFeeRp, s.Revision).Error
}
