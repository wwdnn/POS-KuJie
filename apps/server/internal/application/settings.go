package application

import (
	"context"
	"errors"

	"github.com/thekujie/server/internal/domain"
)

var ErrInvalidSettings = errors.New("invalid settings")

type SettingsRepository interface {
	LockSettings(context.Context) (domain.RoundingSettings, error)
	ReadSettings(context.Context) (domain.RoundingSettings, error)
	SaveSettings(context.Context, domain.RoundingSettings) error
}

type SettingsService struct {
	transactions TransactionRunner
	repository   SettingsRepository
}

func NewSettingsService(transactions TransactionRunner, repository SettingsRepository) *SettingsService {
	return &SettingsService{transactions: transactions, repository: repository}
}

func (s *SettingsService) Current(ctx context.Context) (result domain.RoundingSettings, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.ReadSettings(ctx)
		return err
	})
	return result, err
}

// Update bumps the revision under a row lock so two admins editing at once
// cannot both believe they wrote the latest configuration, and so an order
// priced against revision N can detect that pricing rules have moved.
func (s *SettingsService) Update(ctx context.Context, requested domain.RoundingSettings) (result domain.RoundingSettings, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if (requested.Mode == "none") != (requested.MultipleRp == 0) {
			return ErrInvalidSettings
		}
		if requested.MultipleRp < 0 || requested.TakeawayFeeRp < 0 {
			return ErrInvalidSettings
		}
		switch requested.Mode {
		case "none", "up", "down":
		default:
			return ErrInvalidSettings
		}
		current, err := s.repository.LockSettings(ctx)
		if err != nil {
			return err
		}
		requested.Revision = current.Revision + 1
		if err := s.repository.SaveSettings(ctx, requested); err != nil {
			return err
		}
		result = requested
		return nil
	})
	return result, err
}
