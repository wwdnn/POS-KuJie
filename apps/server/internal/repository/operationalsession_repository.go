package repository

import (
	"errors"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

type OperationalSessionRepository struct {
	Repository[entity.OperationalSession]
}

func NewOperationalSessionRepository() *OperationalSessionRepository {
	return &OperationalSessionRepository{}
}

// FindOpen answers nil, nil when no shift is open.
func (r *OperationalSessionRepository) FindOpen(tx *gorm.DB) (*entity.OperationalSession, error) {
	var s entity.OperationalSession
	err := tx.Where("status <> ?", "closed").Take(&s).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &s, err
}

// List returns shifts newest first from the keyset position `after`.
func (r *OperationalSessionRepository) List(tx *gorm.DB, after *model.Cursor, limit int) ([]entity.OperationalSession, error) {
	q := tx.Model(&entity.OperationalSession{})
	if after != nil {
		// row-value comparison keeps the (opened_at, id) keyset on one index scan.
		q = q.Where("(opened_at, id) < (?, ?)", after.At, after.ID)
	}
	rows := make([]entity.OperationalSession, 0, limit)
	err := q.Order("opened_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
