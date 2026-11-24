package repository

import (
	"time"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
)

type MediaRepository struct{}

func NewMediaRepository() *MediaRepository { return &MediaRepository{} }

// mediaInUseSQL is true for a media row some setting still points at. Every sweep and
// every delete must use it, or a menu edit would orphan the QRIS image.
const mediaInUseSQL = `exists (select 1 from menu_items m where m.media_id=media_objects.id)
	or exists (select 1 from qris_settings q where q.media_id=media_objects.id)
	or exists (select 1 from receipt_template t where t.logo_media_id=media_objects.id)`

// Save is idempotent per hash. An orphan or staged row is revived as staged with a fresh
// clock, so collection cannot take a photo uploaded again. An active row stays active.
func (r *MediaRepository) Save(tx *gorm.DB, o entity.MediaObjectView) error {
	// Raw: ON CONFLICT with CASE expressions on the old row is not expressible in the builder.
	return tx.Exec(`insert into media_objects(id,mime,bytes,width,height) values(?,?,?,?,?)
		on conflict(id) do update set
			status = case when media_objects.status='active' then 'active' else 'staged' end,
			orphaned_at = null,
			created_at = case when media_objects.status='active' then media_objects.created_at else now() end`,
		o.ID, o.Mime, o.Bytes, o.Width, o.Height).Error
}

// Expire locks the rows it deletes and skips any a concurrent upload holds; referenced rows are never taken.
func (r *MediaRepository) Expire(tx *gorm.DB, orphanedBefore, stagedBefore time.Time) ([]string, error) {
	var ids []string
	// Raw: delete ... where id in (select ... for update skip locked) returning.
	err := tx.Raw(`delete from media_objects where id in (
		select id from media_objects
		where ((status='orphan' and orphaned_at < ?) or (status='staged' and created_at < ?))
		  and not (`+mediaInUseSQL+`)
		for update skip locked) returning id`, orphanedBefore, stagedBefore).Scan(&ids).Error
	return ids, err
}

// OrphanUnused retires active photos nothing references. O(active media), seq scan.
func OrphanUnusedMedia(tx *gorm.DB) error {
	return tx.Exec(`update media_objects set status='orphan', orphaned_at=now()
		where status='active' and not (` + mediaInUseSQL + `)`).Error
}

// ActivateMedia marks a staged or orphaned photo active again.
func ActivateMedia(tx *gorm.DB, id string) error {
	return tx.Exec(`update media_objects set status='active', orphaned_at=null where id=?`, id).Error
}

// Bytes returns the stored card size; ok=false when the row is missing.
func (r *MediaRepository) Bytes(tx *gorm.DB, id string) (int, bool, error) {
	var rows []int
	err := tx.Model(&struct{ Bytes int }{}).Table("media_objects").Where("id = ?", id).Pluck("bytes", &rows).Error
	if err != nil || len(rows) == 0 {
		return 0, false, err
	}
	return rows[0], true, nil
}
