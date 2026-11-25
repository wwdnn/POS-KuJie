package usecase

import (
	"context"

	"github.com/thekujie/server/internal/repository"
	"github.com/thekujie/server/internal/telemetry"
	"gorm.io/gorm"
)

type StatsUseCase struct {
	DB   *gorm.DB
	Repo *repository.StatsRepository
}

func NewStatsUseCase(db *gorm.DB, repo *repository.StatsRepository) *StatsUseCase {
	return &StatsUseCase{DB: db, Repo: repo}
}

func (c *StatsUseCase) Read(ctx context.Context) (telemetry.Stats, error) {
	return c.Repo.Read(c.DB.WithContext(ctx))
}
