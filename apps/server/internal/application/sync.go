package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var ErrCursorExpired = errors.New("cursor epoch mismatch")

// MaxChangesPage caps one sync page so a device that has been offline for a
// day pulls the backlog in bounded steps instead of one response large enough
// to exhaust its memory.
const MaxChangesPage = 100

// MaxPushBatch caps one offline flush. A tablet that was off the network all
// evening uploads in bounded batches, so one oversized request cannot hold a
// transaction open long enough to stall the counter.
const MaxPushBatch = 25

type SyncOutcome struct {
	ActionID        string `json:"action_id"`
	Outcome         string `json:"outcome"`
	BusinessApplied bool   `json:"business_applied"`
	DurablyArchived bool   `json:"durably_archived"`
	Code            string `json:"code,omitempty"`
}

// SyncPushTypes is the allowlist of staff actions accepted through sync/push.
// Admin online-only actions are deliberately absent: a price or table change
// replayed from a stale device would overwrite decisions made since.
func SyncPushTypes() map[string]bool {
	return map[string]bool{
		"menu.set_availability":  true,
		"work.record_production": true,
		"work.record_dispatch":   true,
		"work.record_delivery":   true,
		"emergency.match_note":   true,
		"order.record_issue":     true,
		"order.record_cash_sale": true,
		"payment.record_cash":    true,
		"cash.record_movement":   true,
		"print.record_job":       true,
		"print.record_attempt":   true,
	}
}

type SyncRepository interface {
	Epoch(ctx context.Context) (string, error)
	Position(ctx context.Context) (int64, error)
	ChangesSince(ctx context.Context, position int64, limit int) ([]Change, error)
}

type SyncService struct {
	transactions TransactionRunner
	repository   SyncRepository
}

func NewSyncService(transactions TransactionRunner, repository SyncRepository) *SyncService {
	return &SyncService{transactions: transactions, repository: repository}
}

type SyncPage struct {
	Changes []Change `json:"changes"`
	Cursor  string   `json:"cursor"`
	Epoch   string   `json:"epoch"`
	HasMore bool     `json:"has_more"`
}

// Since returns the changes a device has not seen. The cursor carries the
// epoch so a database that was restored from backup, and therefore renumbered
// its change log, rejects old cursors rather than letting a device believe it
// is up to date while missing everything.
func (s *SyncService) Since(ctx context.Context, cursor string, limit int) (page SyncPage, err error) {
	if limit <= 0 || limit > MaxChangesPage {
		limit = MaxChangesPage
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		epoch, err := s.repository.Epoch(ctx)
		if err != nil {
			return err
		}
		position := int64(0)
		if cursor != "" {
			position, err = parseCursor(cursor, epoch)
			if err != nil {
				return err
			}
		}
		// One extra row tells us whether a further page exists without a
		// second count query.
		changes, err := s.repository.ChangesSince(ctx, position, limit+1)
		if err != nil {
			return err
		}
		page.HasMore = len(changes) > limit
		if page.HasMore {
			changes = changes[:limit]
		}
		page.Changes = changes
		last := position
		if len(changes) > 0 {
			last = changes[len(changes)-1].Position
		}
		page.Epoch = epoch
		page.Cursor = fmt.Sprintf("%s:%d", epoch, last)
		return nil
	})
	return page, err
}

func parseCursor(cursor, epoch string) (int64, error) {
	i := strings.LastIndex(cursor, ":")
	if i < 0 {
		return 0, ErrCursorExpired
	}
	position, err := strconv.ParseInt(cursor[i+1:], 10, 64)
	if err != nil || cursor[:i] != epoch || position < 0 {
		return 0, ErrCursorExpired
	}
	return position, nil
}
