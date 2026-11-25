package usecase

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

type SyncUseCase struct {
	DB      *gorm.DB
	Actions *ActionUseCase
	Repo    *repository.SyncRepository
}

func NewSyncUseCase(db *gorm.DB, actions *ActionUseCase, repo *repository.SyncRepository) *SyncUseCase {
	return &SyncUseCase{DB: db, Actions: actions, Repo: repo}
}

func (c *SyncUseCase) Since(ctx context.Context, cursor string, limit int) (page model.SyncPage, err error) {
	if limit <= 0 || limit > model.MaxChangesPage {
		limit = model.MaxChangesPage
	}

	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	epoch, err := c.Repo.Epoch(tx)
	if err != nil {
		return page, err
	}

	position := int64(0)
	if cursor != "" {
		position, err = parseSyncCursor(cursor, epoch)
		if err != nil {
			return page, err
		}
	}

	changes, err := c.Repo.ChangesSince(tx, position, limit+1)
	if err != nil {
		return page, err
	}
	page.HasMore = len(changes) > limit
	if page.HasMore {
		changes = changes[:limit]
	}

	page.Changes, page.Epoch = changes, epoch
	if len(changes) > 0 {
		position = changes[len(changes)-1].Position
	}

	page.Cursor = fmt.Sprintf("%s:%d", epoch, position)
	err = tx.Commit().Error
	return page, err
}

func parseSyncCursor(cursor, epoch string) (int64, error) {
	i := strings.LastIndexByte(cursor, ':')
	if i < 0 || cursor[:i] != epoch {
		return 0, model.ErrCursorExpired
	}
	position, err := strconv.ParseInt(cursor[i+1:], 10, 64)
	if err != nil || position < 0 {
		return 0, model.ErrCursorExpired
	}
	return position, nil
}

func SyncPushTypes() map[string]bool {
	return map[string]bool{
		"menu.set_availability": true, "work.record_production": true, "work.record_dispatch": true,
		"work.record_delivery": true, "emergency.match_note": true, "order.record_issue": true,
		"order.record_cash_sale": true, "payment.record_cash": true, "cash.record_movement": true,
		"print.record_job": true, "print.record_attempt": true,
	}
}
