package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type CatalogAdminRepository struct {
	transactions *TransactionRunner
}

func NewCatalogAdminRepository(transactions *TransactionRunner) *CatalogAdminRepository {
	return &CatalogAdminRepository{transactions: transactions}
}

// versionTables is an allowlist: the table name reaches SQL as an identifier,
// not a bind parameter, so only names this file knows may ever get there.
var versionTables = map[string]bool{
	"menu_categories": true,
	"work_groups":     true,
	"menu_items":      true,
	"option_groups":   true,
	"cafe_tables":     true,
}

func (r *CatalogAdminRepository) CurrentVersion(ctx context.Context, table, id string) (int64, error) {
	if !versionTables[table] {
		return 0, application.ErrInvalidCatalog
	}
	var version int64
	err := r.transactions.QueryRow(ctx, fmt.Sprintf(`select version from %s where id=$1 for update`, table), id).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return version, err
}

func (r *CatalogAdminRepository) UpsertCategory(ctx context.Context, category domain.MenuCategory) error {
	_, err := r.transactions.Exec(ctx, `insert into menu_categories(id,name,display_order,active,version) values($1,$2,$3,$4,$5)
		on conflict(id) do update set name=excluded.name, display_order=excluded.display_order, active=excluded.active, version=excluded.version`,
		category.ID, category.Name, category.DisplayOrder, category.Active, category.Version)
	return err
}

func (r *CatalogAdminRepository) UpsertWorkGroup(ctx context.Context, group domain.WorkGroup) error {
	_, err := r.transactions.Exec(ctx, `insert into work_groups(id,name,active,version) values($1,$2,$3,$4)
		on conflict(id) do update set name=excluded.name, active=excluded.active, version=excluded.version`,
		group.ID, group.Name, group.Active, group.Version)
	if err != nil {
		return err
	}
	// New group gets its ticket layout row in the same transaction (title = group name).
	_, err = r.transactions.Exec(ctx, `insert into ticket_template(group_id,title,footer,revision,updated_by) values($1,$2,'',1,'system') on conflict(group_id) do nothing`, group.ID, group.Name)
	return err
}

func (r *CatalogAdminRepository) UpsertMenuItem(ctx context.Context, item domain.MenuItem) error {
	if _, err := r.transactions.Exec(ctx, `insert into menu_items(id,category_id,work_group_id,name,description,display_order,price_rp,available,active,media_id,version)
		values($1,$2,$3,$4,$5,$6,$7,$8,$9,nullif($10,''),$11)
		on conflict(id) do update set category_id=excluded.category_id, work_group_id=excluded.work_group_id,
			name=excluded.name, description=excluded.description, display_order=excluded.display_order,
			price_rp=excluded.price_rp, available=excluded.available, active=excluded.active,
			media_id=excluded.media_id, version=excluded.version`,
		item.ID, item.CategoryID, item.WorkGroupID, item.Name, item.Description, item.DisplayOrder, item.PriceRp,
		item.Available, item.Active, item.MediaID, item.Version); err != nil {
		return invalidIfConstraint(err)
	}
	// Attach the photo, then retire any photo no menu item uses any more. Both
	// run in the edit's transaction so a rollback leaves the old photo live.
	if item.MediaID != "" {
		if _, err := r.transactions.Exec(ctx, `update media_objects set status='active', orphaned_at=null where id=$1`, item.MediaID); err != nil {
			return err
		}
	}
	if err := orphanUnusedMedia(ctx, r.transactions); err != nil {
		return err
	}
	// The link rows are replaced wholesale: an edit that drops an option
	// group must actually drop it, not leave the old choice on the menu.
	if _, err := r.transactions.Exec(ctx, `delete from menu_option_group_links where menu_id=$1`, item.ID); err != nil {
		return err
	}
	for order, groupID := range item.OptionGroupIDs {
		if _, err := r.transactions.Exec(ctx, `insert into menu_option_group_links(menu_id,group_id,display_order) values($1,$2,$3)`, item.ID, groupID, order); err != nil {
			return invalidIfConstraint(err)
		}
	}
	return nil
}

func (r *CatalogAdminRepository) UpsertOptionGroup(ctx context.Context, group domain.OptionGroup) error {
	if _, err := r.transactions.Exec(ctx, `insert into option_groups(id,name,min_select,max_select,active,version) values($1,$2,$3,$4,true,$5)
		on conflict(id) do update set name=excluded.name, min_select=excluded.min_select,
			max_select=excluded.max_select, version=excluded.version`,
		group.ID, group.Name, group.Min, group.Max, group.Version); err != nil {
		return err
	}
	// Options are deactivated rather than deleted: an order placed last week
	// still has to render the choice the guest actually made.
	if _, err := r.transactions.Exec(ctx, `update menu_options set active=false where group_id=$1`, group.ID); err != nil {
		return err
	}
	for order, option := range group.Options {
		if _, err := r.transactions.Exec(ctx, `insert into menu_options(id,group_id,name,price_delta_rp,display_order,active) values($1,$2,$3,$4,$5,true)
			on conflict(id) do update set group_id=excluded.group_id, name=excluded.name,
				price_delta_rp=excluded.price_delta_rp, display_order=excluded.display_order, active=true`,
			option.ID, group.ID, option.Name, option.PriceRp, order); err != nil {
			return err
		}
	}
	return nil
}

// UpsertTable keeps the stored QR when tokenHash is nil (update without code),
// so renaming a table never invalidates the printed QR. A legacy row updated
// with nil hash stays NULL-token (admin regenerates to make it printable).
func (r *CatalogAdminRepository) UpsertTable(ctx context.Context, table domain.Table, tokenHash []byte) error {
	_, err := r.transactions.Exec(ctx, `insert into cafe_tables(id,name,qr_token_hash,qr_token,active,version) values($1,$2,$3,$4,$5,$6)
	on conflict(id) do update set name=excluded.name, qr_token_hash=coalesce(excluded.qr_token_hash, cafe_tables.qr_token_hash),
		qr_token=coalesce(excluded.qr_token, cafe_tables.qr_token), active=excluded.active, version=excluded.version`,
		table.ID, table.Name, tokenHash, nullString(table.Code), table.Active, table.Version)
	// A duplicate name (or token) is bad input, not a server fault.
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return application.ErrInvalidCatalog
	}
	return err
}

// nullString maps "" to SQL NULL: qr_token has no empty value, only absence.
func nullString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (r *CatalogAdminRepository) LockMenuItem(ctx context.Context, menuID string) (*domain.MenuItem, error) {
	var item domain.MenuItem
	err := r.transactions.QueryRow(ctx, `select id,category_id,work_group_id,name,description,display_order,price_rp,available,active,coalesce(media_id,''),version
		from menu_items where id=$1 for update`, menuID).
		Scan(&item.ID, &item.CategoryID, &item.WorkGroupID, &item.Name, &item.Description, &item.DisplayOrder, &item.PriceRp, &item.Available, &item.Active, &item.MediaID, &item.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (r *CatalogAdminRepository) SetMenuAvailability(ctx context.Context, menuID string, available bool, version int64) error {
	_, err := r.transactions.Exec(ctx, `update menu_items set available=$2, version=$3 where id=$1`, menuID, available, version)
	return err
}

func (r *CatalogAdminRepository) MediaExists(ctx context.Context, id string) (bool, error) {
	var ok bool
	err := r.transactions.QueryRow(ctx, `select exists(select 1 from media_objects where id=$1)`, id).Scan(&ok)
	return ok, err
}

// invalidIfConstraint turns a broken reference or CHECK into a client error:
// an item pointing at a missing category is bad input, not a server fault.
func invalidIfConstraint(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23514") {
		return application.ErrInvalidCatalog
	}
	return err
}

var _ application.CatalogAdminRepository = (*CatalogAdminRepository)(nil)

func (r *CatalogAdminRepository) SetMenuActive(ctx context.Context, menuID string, active bool, version int64) error {
	_, err := r.transactions.Exec(ctx, `update menu_items set active=$2, version=$3 where id=$1`, menuID, active, version)
	return err
}

// OptionGroup reads one group with its active options, for copying.
func (r *CatalogAdminRepository) OptionGroup(ctx context.Context, id string) (*domain.OptionGroup, error) {
	var group domain.OptionGroup
	err := r.transactions.QueryRow(ctx, `select id,name,min_select,max_select,version from option_groups where id=$1 and active`, id).
		Scan(&group.ID, &group.Name, &group.Min, &group.Max, &group.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	group.Required, group.Active, group.Options = group.Min > 0, true, []domain.Option{}
	rows, err := r.transactions.Query(ctx, `select id,name,price_delta_rp from menu_options where group_id=$1 and active order by display_order,id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		option := domain.Option{Active: true}
		if err := rows.Scan(&option.ID, &option.Name, &option.PriceRp); err != nil {
			return nil, err
		}
		group.Options = append(group.Options, option)
	}
	return &group, rows.Err()
}

func (r *CatalogAdminRepository) LockTable(ctx context.Context, tableID string) (*domain.Table, error) {
	var t domain.Table
	err := r.transactions.QueryRow(ctx, `select id,name,coalesce(qr_token,''),active,version from cafe_tables where id=$1 for update`, tableID).
		Scan(&t.ID, &t.Name, &t.Code, &t.Active, &t.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

func (r *CatalogAdminRepository) SetTableActive(ctx context.Context, tableID string, active bool, version int64) error {
	_, err := r.transactions.Exec(ctx, `update cafe_tables set active=$2, version=$3 where id=$1`, tableID, active, version)
	return err
}

func (r *CatalogAdminRepository) ReplaceTableToken(ctx context.Context, tableID, token string, hash []byte, version int64) error {
	_, err := r.transactions.Exec(ctx, `update cafe_tables set qr_token=$2, qr_token_hash=$3, version=$4 where id=$1`, tableID, token, hash, version)
	return err
}
