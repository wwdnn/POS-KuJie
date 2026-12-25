package repository

import (
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
)

// CatalogRepository holds the catalog reads: guest catalog, admin lists, tables.
// Plain selects, never a row lock: the guest catalog is the hot path.
type CatalogRepository struct{}

func NewCatalogRepository() *CatalogRepository { return &CatalogRepository{} }

func (r *CatalogRepository) Categories(tx *gorm.DB, all bool) ([]entity.MenuCategory, error) {
	rows, err := tx.Raw(`select id,name,display_order,active,version from menu_categories where (? or active) order by display_order,id`, all).Rows()
	if err != nil {
		return nil, err
	}

	defer rows.Close()
	out := []entity.MenuCategory{}

	for rows.Next() {
		var c entity.MenuCategory
		if err := rows.Scan(&c.ID, &c.Name, &c.DisplayOrder, &c.Active, &c.Version); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *CatalogRepository) WorkGroups(tx *gorm.DB) ([]entity.WorkGroup, error) {
	rows, err := tx.Raw(`select id,name,active,version from work_groups order by name,id`).Rows()
	if err != nil {
		return nil, err
	}

	defer rows.Close()
	out := []entity.WorkGroup{}

	for rows.Next() {
		var g entity.WorkGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Active, &g.Version); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (r *CatalogRepository) MenuItems(tx *gorm.DB, all bool) ([]entity.MenuItemView, error) {
	rows, err := tx.Raw(`select m.id,m.category_id,m.work_group_id,m.name,m.description,m.display_order,coalesce(m.media_id,''),m.price_rp,m.active,m.available,m.version,
		coalesce(json_agg(l.group_id order by l.display_order,l.group_id) filter (where l.group_id is not null),'[]')
		from menu_items m left join menu_option_group_links l on l.menu_id=m.id
		where (? or m.active) group by m.id order by m.display_order,m.id`, all).Rows()
	if err != nil {
		return nil, err
	}

	defer rows.Close()
	out := []entity.MenuItemView{}

	for rows.Next() {
		var m entity.MenuItemView
		var links []byte
		if err := rows.Scan(&m.ID, &m.CategoryID, &m.WorkGroupID, &m.Name, &m.Description, &m.DisplayOrder, &m.MediaID, &m.PriceRp, &m.Active, &m.Available, &m.Version, &links); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(links, &m.OptionGroupIDs); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *CatalogRepository) OptionGroups(tx *gorm.DB, all bool) ([]entity.OptionGroup, error) {
	rows, err := tx.Raw(`select g.id,g.name,g.min_select,g.max_select,g.version,g.active,o.id,o.name,o.price_delta_rp,o.active
		from option_groups g left join menu_options o on o.group_id=g.id and (? or o.active)
		where (? or g.active) order by g.id,o.display_order,o.id`, all, all).Rows()
	if err != nil {
		return nil, err
	}

	defer rows.Close()
	out := []entity.OptionGroup{}
	index := map[string]int{}

	for rows.Next() {
		var id, name string
		var min, max int
		var version int64
		var active bool
		var oid, oname *string
		var oprice *int64
		var oactive *bool
		if err := rows.Scan(&id, &name, &min, &max, &version, &active, &oid, &oname, &oprice, &oactive); err != nil {
			return nil, err
		}

		i, ok := index[id]
		if !ok {
			i = len(out)
			index[id] = i
			out = append(out, entity.OptionGroup{ID: id, Name: name, Min: min, Max: max, Required: min > 0, Active: active, Options: []entity.Option{}, Version: version})
		}
		if oid != nil {
			out[i].Options = append(out[i].Options, entity.Option{ID: *oid, Name: *oname, PriceRp: *oprice, Active: *oactive})
		}
	}

	return out, rows.Err()
}

func (r *CatalogRepository) TableByToken(tx *gorm.DB, hash []byte) (*entity.Table, error) {
	var t entity.Table
	err := tx.Raw(`select id,name,active,version from cafe_tables where qr_token_hash=?`, hash).Row().Scan(&t.ID, &t.Name, &t.Active, &t.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

type TableToken struct {
	Hash  []byte
	Table entity.Table
}

func (r *CatalogRepository) TableTokens(tx *gorm.DB) ([]TableToken, error) {
	rows, err := tx.Raw(`select qr_token_hash,id,name,active,version from cafe_tables where qr_token_hash is not null`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TableToken
	for rows.Next() {
		var t TableToken
		if err := rows.Scan(&t.Hash, &t.Table.ID, &t.Table.Name, &t.Table.Active, &t.Table.Version); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *CatalogRepository) Tables(tx *gorm.DB) ([]entity.Table, error) {
	rows, err := tx.Raw(`select id,name,coalesce(qr_token,''),active,version from cafe_tables order by name`).Rows()
	if err != nil {
		return nil, err
	}

	defer rows.Close()

	out := []entity.Table{}

	for rows.Next() {
		var t entity.Table
		if err := rows.Scan(&t.ID, &t.Name, &t.Code, &t.Active, &t.Version); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
