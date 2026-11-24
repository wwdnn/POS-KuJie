package repository

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
)

// ErrInvalidReference is a broken foreign key, CHECK or unique constraint: bad input, not a server fault.
var ErrInvalidReference = errors.New("invalid reference")

type CatalogAdminRepository struct{}

func NewCatalogAdminRepository() *CatalogAdminRepository { return &CatalogAdminRepository{} }

// versionTables is an allowlist: the table name reaches SQL as an identifier.
var versionTables = map[string]bool{"menu_categories": true, "work_groups": true, "menu_items": true, "option_groups": true, "cafe_tables": true}

func mapConstraint(err error, codes ...string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		for _, c := range codes {
			if pg.Code == c {
				return ErrInvalidReference
			}
		}
	}
	return err
}

// CurrentVersion locks the row and answers 0 when it does not exist.
func (r *CatalogAdminRepository) CurrentVersion(tx *gorm.DB, table, id string) (int64, error) {
	if !versionTables[table] {
		return 0, ErrInvalidReference
	}
	var rows []int64
	err := tx.Raw(fmt.Sprintf(`select version from %s where id=? for update`, table), id).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	return rows[0], nil
}

func (r *CatalogAdminRepository) UpsertCategory(tx *gorm.DB, c entity.MenuCategory) error {
	return tx.Exec(`insert into menu_categories(id,name,display_order,active,version) values(?,?,?,?,?)
		on conflict(id) do update set name=excluded.name, display_order=excluded.display_order, active=excluded.active, version=excluded.version`,
		c.ID, c.Name, c.DisplayOrder, c.Active, c.Version).Error
}

func (r *CatalogAdminRepository) UpsertWorkGroup(tx *gorm.DB, g entity.WorkGroup) error {
	if err := tx.Exec(`insert into work_groups(id,name,active,version) values(?,?,?,?)
		on conflict(id) do update set name=excluded.name, active=excluded.active, version=excluded.version`, g.ID, g.Name, g.Active, g.Version).Error; err != nil {
		return err
	}
	// New group gets its ticket layout row in the same transaction (title = group name).
	return tx.Exec(`insert into ticket_template(group_id,title,footer,revision,updated_by) values(?,?,'',1,'system') on conflict(group_id) do nothing`, g.ID, g.Name).Error
}

func (r *CatalogAdminRepository) UpsertMenuItem(tx *gorm.DB, item entity.MenuItemView) error {
	if err := tx.Exec(`insert into menu_items(id,category_id,work_group_id,name,description,display_order,price_rp,available,active,media_id,version)
		values(?,?,?,?,?,?,?,?,?,nullif(?,''),?)
		on conflict(id) do update set category_id=excluded.category_id, work_group_id=excluded.work_group_id,
			name=excluded.name, description=excluded.description, display_order=excluded.display_order,
			price_rp=excluded.price_rp, available=excluded.available, active=excluded.active,
			media_id=excluded.media_id, version=excluded.version`,
		item.ID, item.CategoryID, item.WorkGroupID, item.Name, item.Description, item.DisplayOrder, item.PriceRp,
		item.Available, item.Active, item.MediaID, item.Version).Error; err != nil {
		return mapConstraint(err, "23503", "23514")
	}
	if item.MediaID != "" {
		if err := tx.Exec(`update media_objects set status='active', orphaned_at=null where id=?`, item.MediaID).Error; err != nil {
			return err
		}
	}
	if err := OrphanUnusedMedia(tx); err != nil {
		return err
	}
	// Link rows are replaced wholesale: an edit that drops an option group must really drop it.
	if err := tx.Exec(`delete from menu_option_group_links where menu_id=?`, item.ID).Error; err != nil {
		return err
	}
	for order, groupID := range item.OptionGroupIDs {
		if err := tx.Exec(`insert into menu_option_group_links(menu_id,group_id,display_order) values(?,?,?)`, item.ID, groupID, order).Error; err != nil {
			return mapConstraint(err, "23503", "23514")
		}
	}
	return nil
}

func (r *CatalogAdminRepository) UpsertOptionGroup(tx *gorm.DB, g entity.OptionGroup) error {
	if err := tx.Exec(`insert into option_groups(id,name,min_select,max_select,active,version) values(?,?,?,?,true,?)
		on conflict(id) do update set name=excluded.name, min_select=excluded.min_select, max_select=excluded.max_select, version=excluded.version`,
		g.ID, g.Name, g.Min, g.Max, g.Version).Error; err != nil {
		return err
	}
	// Options are deactivated, not deleted: last week's order still renders the choice made.
	if err := tx.Exec(`update menu_options set active=false where group_id=?`, g.ID).Error; err != nil {
		return err
	}
	for order, o := range g.Options {
		if err := tx.Exec(`insert into menu_options(id,group_id,name,price_delta_rp,display_order,active) values(?,?,?,?,?,true)
			on conflict(id) do update set group_id=excluded.group_id, name=excluded.name,
				price_delta_rp=excluded.price_delta_rp, display_order=excluded.display_order, active=true`,
			o.ID, g.ID, o.Name, o.PriceRp, order).Error; err != nil {
			return err
		}
	}
	return nil
}

// UpsertTable keeps the stored QR when tokenHash is nil, so renaming never invalidates the printed QR.
func (r *CatalogAdminRepository) UpsertTable(tx *gorm.DB, t entity.Table, tokenHash []byte) error {
	var code any
	if t.Code != "" {
		code = t.Code
	}
	err := tx.Exec(`insert into cafe_tables(id,name,qr_token_hash,qr_token,active,version) values(?,?,?,?,?,?)
		on conflict(id) do update set name=excluded.name, qr_token_hash=coalesce(excluded.qr_token_hash, cafe_tables.qr_token_hash),
			qr_token=coalesce(excluded.qr_token, cafe_tables.qr_token), active=excluded.active, version=excluded.version`,
		t.ID, t.Name, tokenHash, code, t.Active, t.Version).Error
	return mapConstraint(err, "23505")
}

func (r *CatalogAdminRepository) LockMenuItem(tx *gorm.DB, id string) (*entity.MenuItemView, error) {
	var item entity.MenuItemView
	res := tx.Raw(`select id,category_id,work_group_id,name,description,display_order,price_rp,available,active,coalesce(media_id,''),version
		from menu_items where id=? for update`, id).Row()
	if err := res.Scan(&item.ID, &item.CategoryID, &item.WorkGroupID, &item.Name, &item.Description, &item.DisplayOrder, &item.PriceRp, &item.Available, &item.Active, &item.MediaID, &item.Version); err != nil {
		return nil, noRows(err)
	}
	return &item, nil
}

func noRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func (r *CatalogAdminRepository) MediaExists(tx *gorm.DB, id string) (bool, error) {
	var ok bool
	err := tx.Raw(`select exists(select 1 from media_objects where id=?)`, id).Row().Scan(&ok)
	return ok, err
}

func (r *CatalogAdminRepository) SetMenuAvailability(tx *gorm.DB, id string, available bool, version int64) error {
	return tx.Exec(`update menu_items set available=?, version=? where id=?`, available, version, id).Error
}

func (r *CatalogAdminRepository) SetMenuActive(tx *gorm.DB, id string, active bool, version int64) error {
	return tx.Exec(`update menu_items set active=?, version=? where id=?`, active, version, id).Error
}

// OptionGroup reads one group with its active options, for copying. nil when absent or inactive.
func (r *CatalogAdminRepository) OptionGroup(tx *gorm.DB, id string) (*entity.OptionGroup, error) {
	var g entity.OptionGroup
	if err := tx.Raw(`select id,name,min_select,max_select,version from option_groups where id=? and active`, id).Row().
		Scan(&g.ID, &g.Name, &g.Min, &g.Max, &g.Version); err != nil {
		return nil, noRows(err)
	}
	g.Required, g.Active, g.Options = g.Min > 0, true, []entity.Option{}
	rows, err := tx.Raw(`select id,name,price_delta_rp from menu_options where group_id=? and active order by display_order,id`, id).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		o := entity.Option{Active: true}
		if err := rows.Scan(&o.ID, &o.Name, &o.PriceRp); err != nil {
			return nil, err
		}
		g.Options = append(g.Options, o)
	}
	return &g, rows.Err()
}

func (r *CatalogAdminRepository) LockTable(tx *gorm.DB, id string) (*entity.Table, error) {
	var t entity.Table
	if err := tx.Raw(`select id,name,coalesce(qr_token,''),active,version from cafe_tables where id=? for update`, id).Row().
		Scan(&t.ID, &t.Name, &t.Code, &t.Active, &t.Version); err != nil {
		return nil, noRows(err)
	}
	return &t, nil
}

func (r *CatalogAdminRepository) SetTableActive(tx *gorm.DB, id string, active bool, version int64) error {
	return tx.Exec(`update cafe_tables set active=?, version=? where id=?`, active, version, id).Error
}

func (r *CatalogAdminRepository) ReplaceTableToken(tx *gorm.DB, id, token string, hash []byte, version int64) error {
	return tx.Exec(`update cafe_tables set qr_token=?, qr_token_hash=?, version=? where id=?`, token, hash, version, id).Error
}
