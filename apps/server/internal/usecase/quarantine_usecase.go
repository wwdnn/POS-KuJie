package usecase

import (
	"context"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// MaxClockSkew: an offline action stamped further ahead than this cannot be trusted as
// written by the claimed device clock, so it is quarantined (FR96). T106 (sync) uses it.
// ponytail: only trigger; add device-binding/role checks when sync gains device identity.
const MaxClockSkew = 5 * time.Minute

type QuarantineUseCase struct {
	DB         *gorm.DB
	Log        *logrus.Logger
	Quarantine *repository.QuarantineRepository
}

func NewQuarantineUseCase(db *gorm.DB, log *logrus.Logger, q *repository.QuarantineRepository) *QuarantineUseCase {
	return &QuarantineUseCase{DB: db, Log: log, Quarantine: q}
}

// Archive is the hook T106's sync batch calls inside its own transaction.
func (c *QuarantineUseCase) Archive(tx *gorm.DB, q entity.QuarantinedAction) error {
	q.Status, q.ReceivedAt = "quarantined", q.ReceivedAt.UTC()
	return c.Quarantine.Save(tx, q)
}

func (c *QuarantineUseCase) List(ctx context.Context, status string, after *model.Cursor, limit int) ([]entity.QuarantinedAction, *model.Cursor, error) {
	if status == "" {
		status = "quarantined"
	}
	if status != "quarantined" && status != "approved" && status != "rejected" || limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := c.Quarantine.List(c.DB.WithContext(ctx), status, after, limit+1)
	if err != nil {
		c.Log.WithError(err).Error("quarantine list failed")
		return nil, nil, model.ProblemInternal("Kesalahan server", "Daftar karantina tidak dapat dibaca.")
	}
	var next *model.Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		next = &model.Cursor{At: rows[limit-1].ReceivedAt, ID: rows[limit-1].ActionID}
	}
	return rows, next, nil
}

// Resolve records the admin's decision. It never replays the action: the admin re-enters
// the business effect through the normal online action.
func (c *QuarantineUseCase) Resolve(tx *gorm.DB, actionID, decision, by, note string, at time.Time) (entity.QuarantinedAction, error) {
	if decision != "approved" && decision != "rejected" || actionID == "" || by == "" || len(note) > 500 {
		return entity.QuarantinedAction{}, model.ErrInvalidAction
	}
	return c.Quarantine.Resolve(tx, actionID, decision, by, note, at.UTC())
}
