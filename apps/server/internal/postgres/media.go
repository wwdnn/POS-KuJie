package postgres

import (
	"context"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type MediaRepository struct {
	transactions *TransactionRunner
}

func NewMediaRepository(transactions *TransactionRunner) *MediaRepository {
	return &MediaRepository{transactions: transactions}
}

// Save is idempotent per hash. An orphan or staged row is revived as staged
// with a fresh clock, so garbage collection cannot take a photo that was just
// uploaded again. An active row stays active.
func (r *MediaRepository) Save(ctx context.Context, o domain.MediaObject) error {
	_, err := r.transactions.Exec(ctx, `insert into media_objects(id,mime,bytes,width,height) values($1,$2,$3,$4,$5)
		on conflict(id) do update set
			status = case when media_objects.status='active' then 'active' else 'staged' end,
			orphaned_at = null,
			created_at = case when media_objects.status='active' then media_objects.created_at else now() end`,
		o.ID, o.Mime, o.Bytes, o.Width, o.Height)
	return err
}

// Expire locks the rows it deletes and skips any a concurrent upload holds.
// A row a menu item still references is never taken.
func (r *MediaRepository) Expire(ctx context.Context, orphanedBefore, stagedBefore time.Time) ([]string, error) {
	rows, err := r.transactions.Query(ctx, `delete from media_objects where id in (
		select id from media_objects
		where ((status='orphan' and orphaned_at < $1) or (status='staged' and created_at < $2))
		  and not exists (select 1 from menu_items m where m.media_id=media_objects.id)
		for update skip locked) returning id`, orphanedBefore, stagedBefore)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

var _ application.MediaRepository = (*MediaRepository)(nil)
