package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/application"
)

type BrandingRepository struct{ transactions *TransactionRunner }

func NewBrandingRepository(transactions *TransactionRunner) *BrandingRepository {
	return &BrandingRepository{transactions: transactions}
}

// ReadQRIS: primary-key lookup on the single row, O(1).
func (r *BrandingRepository) ReadQRIS(ctx context.Context) (*application.QRISSetting, error) {
	var q application.QRISSetting
	err := r.transactions.QueryRow(ctx, `select media_id,merchant_name,revision,updated_by,updated_at from qris_settings where id`).
		Scan(&q.MediaID, &q.MerchantName, &q.Revision, &q.UpdatedBy, &q.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &q, err
}

// SaveQRIS upserts the row (atomic revision bump), activates the new media and orphans the old.
func (r *BrandingRepository) SaveQRIS(ctx context.Context, mediaID, merchant, by string) (application.QRISSetting, error) {
	q := application.QRISSetting{MediaID: mediaID, MerchantName: merchant, UpdatedBy: by}
	err := r.transactions.QueryRow(ctx, `insert into qris_settings(id,media_id,merchant_name,revision,updated_by) values(true,$1,$2,1,$3)
		on conflict(id) do update set media_id=excluded.media_id, merchant_name=excluded.merchant_name,
			revision=qris_settings.revision+1, updated_by=excluded.updated_by, updated_at=now()
		returning revision,updated_at`, mediaID, merchant, by).Scan(&q.Revision, &q.UpdatedAt)
	if err != nil {
		return q, mediaFK(err)
	}
	if err := activateMedia(ctx, r.transactions, mediaID); err != nil {
		return q, err
	}
	return q, orphanUnusedMedia(ctx, r.transactions)
}

func (r *BrandingRepository) ReadReceiptTemplate(ctx context.Context) (*application.ReceiptTemplate, time.Time, string, error) {
	var (
		config json.RawMessage
		logo   *string
		t      application.ReceiptTemplate
		at     time.Time
		by     string
	)
	err := r.transactions.QueryRow(ctx, `select config,logo_media_id,revision,updated_by,updated_at from receipt_template where id`).
		Scan(&config, &logo, &t.Revision, &by, &at)
	if errors.Is(err, pgx.ErrNoRows) {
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

func (r *BrandingRepository) MediaBytes(ctx context.Context, id string) (int, bool, error) {
	var n int
	err := r.transactions.QueryRow(ctx, `select bytes from media_objects where id=$1`, id).Scan(&n)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return n, err == nil, err
}

// SaveReceiptTemplate is a compare-and-swap on revision: expected 0 inserts (loses to a concurrent
// first write via ON CONFLICT DO NOTHING), otherwise updates only the expected revision. O(1).
func (r *BrandingRepository) SaveReceiptTemplate(ctx context.Context, t application.ReceiptTemplate, expected int64, by string) (application.ReceiptTemplate, bool, error) {
	logo := any(nil)
	if t.LogoMediaID != "" {
		logo = t.LogoMediaID
	}
	var err error
	var tag pgconn.CommandTag
	if expected == 0 {
		tag, err = r.transactions.Exec(ctx, `insert into receipt_template(id,config,logo_media_id,revision,updated_by) values(true,$1,$2,1,$3) on conflict(id) do nothing`,
			t.ReceiptConfigJSON(), logo, by)
	} else {
		tag, err = r.transactions.Exec(ctx, `update receipt_template set config=$1, logo_media_id=$2, revision=revision+1, updated_by=$3, updated_at=now()
			where id and revision=$4`, t.ReceiptConfigJSON(), logo, by, expected)
	}
	if err != nil {
		return t, false, mediaFK(err)
	}
	if tag.RowsAffected() == 0 {
		return t, false, nil
	}
	t.Revision = expected + 1
	if t.LogoMediaID != "" {
		if err := activateMedia(ctx, r.transactions, t.LogoMediaID); err != nil {
			return t, false, err
		}
	}
	return t, true, orphanUnusedMedia(ctx, r.transactions)
}

// TicketTemplates: left join work_groups->ticket_template on PK, O(G).
func (r *BrandingRepository) TicketTemplates(ctx context.Context) ([]application.TicketTemplate, error) {
	rows, err := r.transactions.Query(ctx, `select g.id, g.name, coalesce(nullif(t.title,''), g.name), coalesce(t.footer,''),
			coalesce(t.revision,0), coalesce(t.updated_by,''), coalesce(t.updated_at,'epoch')
		from work_groups g left join ticket_template t on t.group_id=g.id order by g.name, g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []application.TicketTemplate{}
	for rows.Next() {
		var t application.TicketTemplate
		if err := rows.Scan(&t.GroupID, &t.GroupName, &t.Title, &t.Footer, &t.Revision, &t.UpdatedBy, &t.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *BrandingRepository) LockTicketGroup(ctx context.Context, groupID string) (int64, bool, error) {
	var id string
	err := r.transactions.QueryRow(ctx, `select id from work_groups where id=$1 for update`, groupID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	var revision int64
	err = r.transactions.QueryRow(ctx, `select revision from ticket_template where group_id=$1`, groupID).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, true, nil
	}
	return revision, true, err
}

func (r *BrandingRepository) SaveTicketTemplate(ctx context.Context, t application.TicketTemplate, by string) (application.TicketTemplate, error) {
	t.UpdatedBy = by
	err := r.transactions.QueryRow(ctx, `insert into ticket_template(group_id,title,footer,revision,updated_by) values($1,$2,$3,$4,$5)
		on conflict(group_id) do update set title=excluded.title, footer=excluded.footer, revision=excluded.revision, updated_by=excluded.updated_by, updated_at=now()
		returning updated_at`, t.GroupID, t.Title, t.Footer, t.Revision, by).Scan(&t.UpdatedAt)
	return t, err
}

func mediaFK(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" {
		return application.ErrInvalidBranding
	}
	return err
}

var _ application.BrandingRepository = (*BrandingRepository)(nil)
