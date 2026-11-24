package repository

import (
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

type SyncRepository struct{}

func NewSyncRepository() *SyncRepository { return &SyncRepository{} }

func (r *SyncRepository) Epoch(tx *gorm.DB) (string, error) {
	var epoch string
	// Raw: single-row read of the log epoch.
	err := tx.Raw(`select epoch from publication_state where id=true`).Row().Scan(&epoch)
	return epoch, err
}

func (r *SyncRepository) ChangesSince(tx *gorm.DB, position int64, limit int) ([]model.Change, error) {
	rows := make([]model.Change, 0, limit)
	// Raw: keyset page on the change_log primary key; same SQL as the old API.
	err := tx.Raw(`select position,entity_type,entity_id,operation,payload from change_log where position > ? order by position limit ?`, position, limit).Scan(&rows).Error
	return rows, err
}
