package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type CatalogRepository struct {
	pool *pgxpool.Pool
}

func NewCatalogRepository(pool *pgxpool.Pool) *CatalogRepository {
	return &CatalogRepository{pool: pool}
}

func (r *CatalogRepository) Catalog(ctx context.Context) ([]domain.MenuCategory, []domain.MenuItem, []domain.OptionGroup, error) {
	categories, err := r.categories(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	items, err := r.items(ctx, false)
	if err != nil {
		return nil, nil, nil, err
	}
	groups, err := r.optionGroups(ctx, false)
	if err != nil {
		return nil, nil, nil, err
	}
	return categories, items, groups, nil
}

func (r *CatalogRepository) TableByToken(ctx context.Context, token string) (*domain.Table, error) {
	var table domain.Table
	err := r.pool.QueryRow(ctx, `select id,name,active,version from cafe_tables where qr_token_hash=$1`,
		application.HashToken(token)).Scan(&table.ID, &table.Name, &table.Active, &table.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &table, nil
}

// AllCategories and AllWorkGroups serve the admin master list. Both tables are
// tiny (tens of rows), so an ordered seq scan of the primary key is the right
// plan; display_order has no index and does not need one at this size.
func (r *CatalogRepository) AllCategories(ctx context.Context) ([]domain.MenuCategory, error) {
	rows, err := r.pool.Query(ctx, `select id,name,display_order,active,version from menu_categories order by display_order,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.MenuCategory{}
	for rows.Next() {
		var item domain.MenuCategory
		if err := rows.Scan(&item.ID, &item.Name, &item.DisplayOrder, &item.Active, &item.Version); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *CatalogRepository) AllWorkGroups(ctx context.Context) ([]domain.WorkGroup, error) {
	rows, err := r.pool.Query(ctx, `select id,name,active,version from work_groups order by name,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.WorkGroup{}
	for rows.Next() {
		var group domain.WorkGroup
		if err := rows.Scan(&group.ID, &group.Name, &group.Active, &group.Version); err != nil {
			return nil, err
		}
		result = append(result, group)
	}
	return result, rows.Err()
}

func (r *CatalogRepository) categories(ctx context.Context) ([]domain.MenuCategory, error) {
	rows, err := r.pool.Query(ctx, `select id,name,display_order,active,version from menu_categories where active order by display_order,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.MenuCategory{}
	for rows.Next() {
		var item domain.MenuCategory
		if err := rows.Scan(&item.ID, &item.Name, &item.DisplayOrder, &item.Active, &item.Version); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// AllMenuItems and AllOptionGroups are the admin editor reads: inactive menus,
// groups and options included, one query each (links aggregated, options joined).
func (r *CatalogRepository) AllMenuItems(ctx context.Context) ([]domain.MenuItem, error) {
	return r.items(ctx, true)
}

func (r *CatalogRepository) AllOptionGroups(ctx context.Context) ([]domain.OptionGroup, error) {
	return r.optionGroups(ctx, true)
}

func (r *CatalogRepository) items(ctx context.Context, all bool) ([]domain.MenuItem, error) {
	rows, err := r.pool.Query(ctx, `select m.id,m.category_id,m.work_group_id,m.name,m.description,m.display_order,coalesce(m.media_id,''),m.price_rp,m.active,m.available,m.version,
		coalesce(array_agg(l.group_id order by l.display_order,l.group_id) filter (where l.group_id is not null),'{}')
		from menu_items m left join menu_option_group_links l on l.menu_id=m.id
		where ($1 or m.active) group by m.id order by m.display_order,m.id`, all)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.MenuItem{}
	for rows.Next() {
		var item domain.MenuItem
		if err := rows.Scan(&item.ID, &item.CategoryID, &item.WorkGroupID, &item.Name, &item.Description, &item.DisplayOrder, &item.MediaID, &item.PriceRp, &item.Active, &item.Available, &item.Version, &item.OptionGroupIDs); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *CatalogRepository) optionGroups(ctx context.Context, all bool) ([]domain.OptionGroup, error) {
	rows, err := r.pool.Query(ctx, `select g.id,g.name,g.min_select,g.max_select,g.version,g.active,
		o.id,o.name,o.price_delta_rp,o.active
		from option_groups g left join menu_options o on o.group_id=g.id and ($1 or o.active)
		where ($1 or g.active) order by g.id,o.display_order,o.id`, all)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []domain.OptionGroup{}
	indexes := map[string]int{}
	for rows.Next() {
		var id, name string
		var min, max int
		var version int64
		var optionID, optionName *string
		var optionPrice *int64
		var optionActive *bool
		var groupActive bool
		if err := rows.Scan(&id, &name, &min, &max, &version, &groupActive, &optionID, &optionName, &optionPrice, &optionActive); err != nil {
			return nil, err
		}
		index, ok := indexes[id]
		if !ok {
			index = len(result)
			indexes[id] = index
			result = append(result, domain.OptionGroup{ID: id, Name: name, Min: min, Max: max, Required: min > 0, Active: groupActive, Options: []domain.Option{}, Version: version})
		}
		if optionID != nil {
			result[index].Options = append(result[index].Options, domain.Option{ID: *optionID, Name: *optionName, PriceRp: *optionPrice, Active: *optionActive})
		}
	}
	return result, rows.Err()
}

var _ application.CatalogRepository = (*CatalogRepository)(nil)

func (r *CatalogRepository) Tables(ctx context.Context) ([]domain.Table, error) {
	rows, err := r.pool.Query(ctx, `select id,name,coalesce(qr_token,''),active,version from cafe_tables order by name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tables []domain.Table
	for rows.Next() {
		var t domain.Table
		if err := rows.Scan(&t.ID, &t.Name, &t.Code, &t.Active, &t.Version); err != nil {
			return nil, err
		}
		tables = append(tables, t)
	}
	return tables, rows.Err()
}
