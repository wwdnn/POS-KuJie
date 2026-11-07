package postgres

import (
	"context"

	"github.com/thekujie/server/internal/domain"
)

type SettingsRepository struct {
	transactions *TransactionRunner
}

func NewSettingsRepository(transactions *TransactionRunner) *SettingsRepository {
	return &SettingsRepository{transactions: transactions}
}

// ReadSettings is the lock-free read for hot paths such as the customer status poll.
func (r *SettingsRepository) ReadSettings(ctx context.Context) (domain.RoundingSettings, error) {
	var s domain.RoundingSettings
	err := r.transactions.QueryRow(ctx, `select cash_rounding_mode,rounding_multiple_rp,takeaway_fee_rp,revision
		from cash_settings where id=true`).Scan(&s.Mode, &s.MultipleRp, &s.TakeawayFeeRp, &s.Revision)
	return s, err
}

func (r *SettingsRepository) LockSettings(ctx context.Context) (domain.RoundingSettings, error) {
	var s domain.RoundingSettings
	err := r.transactions.QueryRow(ctx, `select cash_rounding_mode,rounding_multiple_rp,takeaway_fee_rp,revision
		from cash_settings where id=true for update`).Scan(&s.Mode, &s.MultipleRp, &s.TakeawayFeeRp, &s.Revision)
	return s, err
}

func (r *SettingsRepository) SaveSettings(ctx context.Context, s domain.RoundingSettings) error {
	_, err := r.transactions.Exec(ctx, `update cash_settings
		set cash_rounding_mode=$1, rounding_multiple_rp=$2, takeaway_fee_rp=$3, revision=$4, updated_at=now()
		where id=true`, s.Mode, s.MultipleRp, s.TakeawayFeeRp, s.Revision)
	return err
}
