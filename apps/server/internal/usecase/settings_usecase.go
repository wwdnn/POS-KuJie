package usecase

import (
	"context"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

type SettingsUseCase struct {
	DB                 *gorm.DB
	Log                *logrus.Logger
	Validate           *validator.Validate
	SettingsRepository *repository.SettingsRepository
}

func NewSettingsUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate, r *repository.SettingsRepository) *SettingsUseCase {
	return &SettingsUseCase{DB: db, Log: logger, Validate: validate, SettingsRepository: r}
}

// Current never locks: the customer status poll calls it.
func (c *SettingsUseCase) Current(ctx context.Context) (entity.RoundingSettings, error) {
	s, err := c.SettingsRepository.Read(c.DB.WithContext(ctx))
	if err != nil {
		c.Log.WithError(err).Error("read settings failed")
		return s, model.ProblemInternal("Kesalahan server", "Pengaturan tidak dapat dibaca.")
	}
	return s, nil
}

// UpdateTx bumps the revision under a row lock so two admins editing at once cannot both
// believe they wrote the latest configuration. Runs in the caller's transaction.
func (c *SettingsUseCase) UpdateTx(tx *gorm.DB, requested entity.RoundingSettings) (entity.RoundingSettings, error) {
	if (requested.Mode == "none") != (requested.MultipleRp == 0) || requested.MultipleRp < 0 || requested.TakeawayFeeRp < 0 {
		return requested, model.ErrInvalidSettings
	}
	switch requested.Mode {
	case "none", "up", "down":
	default:
		return requested, model.ErrInvalidSettings
	}
	current, err := c.SettingsRepository.Lock(tx)
	if err != nil {
		return requested, err
	}
	requested.Revision = current.Revision + 1
	return requested, c.SettingsRepository.Save(tx, requested)
}

// Update is the direct PUT /staff/settings path (no action ledger).
func (c *SettingsUseCase) Update(ctx context.Context, requested entity.RoundingSettings) (entity.RoundingSettings, error) {
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	out, err := c.UpdateTx(tx, requested)
	if err == nil {
		err = tx.Commit().Error
	}
	if err != nil {
		if err == model.ErrInvalidSettings {
			return out, model.ProblemInvalidSettings()
		}
		c.Log.WithError(err).Error("update settings failed")
		return out, model.ProblemInternal("Kesalahan server", "Pengaturan tidak dapat disimpan.")
	}
	return out, nil
}
