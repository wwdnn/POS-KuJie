package usecase

import (
	"context"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// T102 covers the read side only (current, history). Open/stop/resume/close go
// through POST /staff/actions and move with the action ledger (T106).
type OperationalSessionUseCase struct {
	DB                           *gorm.DB
	Log                          *logrus.Logger
	Validate                     *validator.Validate
	OperationalSessionRepository *repository.OperationalSessionRepository
}

func NewOperationalSessionUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate,
	operationalSessionRepository *repository.OperationalSessionRepository) *OperationalSessionUseCase {
	return &OperationalSessionUseCase{DB: db, Log: logger, Validate: validate, OperationalSessionRepository: operationalSessionRepository}
}

// Current reports the open shift. No shift is a normal state, not a failure:
// clients overwrite any cached session with status "not_open".
func (c *OperationalSessionUseCase) Current(ctx context.Context) (*model.OperationalSessionResponse, error) {
	open, err := c.OperationalSessionRepository.FindOpen(c.DB.WithContext(ctx))
	if err != nil {
		c.Log.WithError(err).Error("error reading current session")
		return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibaca.")
	}
	if open == nil {
		return &model.OperationalSessionResponse{Status: string(domain.NotOpen)}, nil
	}
	return converter.OperationalSessionToResponse(open), nil
}

// History returns newest shifts first. It reads limit+1 rows so the caller
// learns whether another page exists without a count query.
func (c *OperationalSessionUseCase) History(ctx context.Context, after *model.Cursor, limit int) ([]model.OperationalSessionSummary, *model.Cursor, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := c.OperationalSessionRepository.List(c.DB.WithContext(ctx), after, limit+1)
	if err != nil {
		c.Log.WithError(err).Error("error listing sessions")
		return nil, nil, model.ProblemInternal("Terjadi kesalahan", "Coba lagi.")
	}
	var next *model.Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		next = &model.Cursor{At: rows[limit-1].OpenedAt, ID: rows[limit-1].ID}
	}
	out := make([]model.OperationalSessionSummary, 0, len(rows))
	for i := range rows {
		out = append(out, converter.OperationalSessionToSummary(&rows[i]))
	}
	return out, next, nil
}
