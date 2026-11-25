package repository

import (
	"time"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
)

type MediaRepository struct{}

func NewMediaRepository() *MediaRepository { return &MediaRepository{} }

const mediaInUseSQL = `exists (select 1 from menu_items m where m.media_id=media_objects.id)
	or exists (select 1 from qris_settings q where q.media_id=media_objects.id)
	or exists (select 1 from receipt_template t where t.logo_media_id=media_objects.id)`

func (r *MediaRepository) Save(tx *gorm.DB, o entity.MediaObjectView) error {
	// Raw: ON CONFLICT with CASE expressions on the old row is not expressible in the builder.
	return tx.Exec(`insert into media_objects(id,mime,bytes,width,height) values(?,?,?,?,?)
		on conflict(id) do update set
			status = case when media_objects.status='active' then 'active' else 'staged' end,
			orphaned_at = null,
			created_at = case when media_objects.status='active' then media_objects.created_at else now() end`,
		o.ID, o.Mime, o.Bytes, o.Width, o.Height).Error
}

func (r *MediaRepository) Expire(tx *gorm.DB, orphanedBefore, stagedBefore time.Time) ([]string, error) {
	var ids []string
	err := tx.Raw(`delete from media_objects where id in (
		select id from media_objects
		where ((status='orphan' and orphaned_at < ?) or (status='staged' and created_at < ?))
		  and not (`+mediaInUseSQL+`)
		for update skip locked) returning id`, orphanedBefore, stagedBefore).Scan(&ids).Error
	return ids, err
}

func OrphanUnusedMedia(tx *gorm.DB) error {
	return tx.Exec(`update media_objects set status='orphan', orphaned_at=now()
		where status='active' and not (` + mediaInUseSQL + `)`).Error
}

func ActivateMedia(tx *gorm.DB, id string) error {
	return tx.Exec(`update media_objects set status='active', orphaned_at=null where id=?`, id).Error
}

func (r *MediaRepository) Bytes(tx *gorm.DB, id string) (int, bool, error) {
	var rows []int
	err := tx.Model(&struct{ Bytes int }{}).Table("media_objects").Where("id = ?", id).Pluck("bytes", &rows).Error
	if err != nil || len(rows) == 0 {
		return 0, false, err
	}
	return rows[0], true, nil
}
