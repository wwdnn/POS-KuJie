package repository

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

type BrandingRepository struct{}

func NewBrandingRepository() *BrandingRepository { return &BrandingRepository{} }

// ReadQRIS: primary key lookup of the single row. nil = none saved.
func (r *BrandingRepository) ReadQRIS(tx *gorm.DB) (*model.QRISSetting, error) {
	var q model.QRISSetting
	err := tx.Raw(`select media_id,merchant_name,revision,updated_by,updated_at from qris_settings where id`).
		Row().Scan(&q.MediaID, &q.MerchantName, &q.Revision, &q.UpdatedBy, &q.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &q, err
}

// SaveQRIS upserts the row (atomic revision bump), activates the new media and orphans the old.
func (r *BrandingRepository) SaveQRIS(tx *gorm.DB, mediaID, merchant, by string) (model.QRISSetting, error) {
	q := model.QRISSetting{MediaID: mediaID, MerchantName: merchant, UpdatedBy: by}
	err := tx.Raw(`insert into qris_settings(id,media_id,merchant_name,revision,updated_by) values(true,?,?,1,?)
		on conflict(id) do update set media_id=excluded.media_id, merchant_name=excluded.merchant_name,
			revision=qris_settings.revision+1, updated_by=excluded.updated_by, updated_at=now()
		returning revision,updated_at`, mediaID, merchant, by).Row().Scan(&q.Revision, &q.UpdatedAt)
	if err != nil {
		return q, mapConstraint(err, "23503")
	}
	if err := ActivateMedia(tx, mediaID); err != nil {
		return q, err
	}
	return q, OrphanUnusedMedia(tx)
}

func (r *BrandingRepository) ReadReceiptTemplate(tx *gorm.DB) (*model.ReceiptTemplate, time.Time, string, error) {
	var (
		config []byte
		logo   *string
		t      model.ReceiptTemplate
		at     time.Time
		by     string
	)
	err := tx.Raw(`select config,logo_media_id,revision,updated_by,updated_at from receipt_template where id`).
		Row().Scan(&config, &logo, &t.Revision, &by, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, at, "", nil
	}
	if err != nil {
		return nil, at, "", err
	}
	if err := json.Unmarshal(config, &t); err != nil {
		return nil, at, "", err
	}
	if logo != nil {
		t.LogoMediaID = *logo
	}
	return &t, at, by, nil
}

// SaveReceiptTemplate is a compare-and-swap on revision: expected 0 inserts (loses to a concurrent
// first write via ON CONFLICT DO NOTHING), otherwise updates only the expected revision.
func (r *BrandingRepository) SaveReceiptTemplate(tx *gorm.DB, t model.ReceiptTemplate, expected int64, by string) (model.ReceiptTemplate, bool, error) {
	logo := any(nil)
	if t.LogoMediaID != "" {
		logo = t.LogoMediaID
	}
	var res *gorm.DB
	if expected == 0 {
		res = tx.Exec(`insert into receipt_template(id,config,logo_media_id,revision,updated_by) values(true,?,?,1,?) on conflict(id) do nothing`,
			string(t.ReceiptConfigJSON()), logo, by)
	} else {
		res = tx.Exec(`update receipt_template set config=?, logo_media_id=?, revision=revision+1, updated_by=?, updated_at=now() where id and revision=?`,
			string(t.ReceiptConfigJSON()), logo, by, expected)
	}
	if res.Error != nil {
		return t, false, mapConstraint(res.Error, "23503")
	}
	if res.RowsAffected == 0 {
		return t, false, nil
	}
	t.Revision = expected + 1
	if t.LogoMediaID != "" {
		if err := ActivateMedia(tx, t.LogoMediaID); err != nil {
			return t, false, err
		}
	}
	return t, true, OrphanUnusedMedia(tx)
}

// TicketTemplates: work_groups left join ticket_template on the primary key.
func (r *BrandingRepository) TicketTemplates(tx *gorm.DB) ([]model.TicketTemplate, error) {
	rows, err := tx.Raw(`select g.id, g.name, coalesce(nullif(t.title,''), g.name), coalesce(t.footer,''),
			coalesce(t.revision,0), coalesce(t.updated_by,''), coalesce(t.updated_at,'epoch')
		from work_groups g left join ticket_template t on t.group_id=g.id order by g.name, g.id`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.TicketTemplate{}
	for rows.Next() {
		var t model.TicketTemplate
		if err := rows.Scan(&t.GroupID, &t.GroupName, &t.Title, &t.Footer, &t.Revision, &t.UpdatedBy, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// LockTicketGroup locks the group row; exists=false when gone, revision 0 when it has no template row.
func (r *BrandingRepository) LockTicketGroup(tx *gorm.DB, groupID string) (int64, bool, error) {
	var id string
	err := tx.Raw(`select id from work_groups where id=? for update`, groupID).Row().Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	var revision int64
	err = tx.Raw(`select revision from ticket_template where group_id=?`, groupID).Row().Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, true, nil
	}
	return revision, true, err
}

func (r *BrandingRepository) SaveTicketTemplate(tx *gorm.DB, t model.TicketTemplate, by string) (model.TicketTemplate, error) {
	t.UpdatedBy = by
	err := tx.Raw(`insert into ticket_template(group_id,title,footer,revision,updated_by) values(?,?,?,?,?)
		on conflict(group_id) do update set title=excluded.title, footer=excluded.footer, revision=excluded.revision, updated_by=excluded.updated_by, updated_at=now()
		returning updated_at`, t.GroupID, t.Title, t.Footer, t.Revision, by).Row().Scan(&t.UpdatedAt)
	return t, err
}
