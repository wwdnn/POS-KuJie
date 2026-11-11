package application

import (
	"context"

	"github.com/thekujie/server/internal/domain"
)

type CatalogRepository interface {
	Catalog(context.Context) ([]domain.MenuCategory, []domain.MenuItem, []domain.OptionGroup, error)
	// AllCategories and AllWorkGroups are the admin master reads: unlike
	// Catalog they include inactive rows and versions, which an editor needs
	// to quote for optimistic concurrency.
	AllCategories(ctx context.Context) ([]domain.MenuCategory, error)
	AllWorkGroups(ctx context.Context) ([]domain.WorkGroup, error)
	AllMenuItems(ctx context.Context) ([]domain.MenuItem, error)
	AllOptionGroups(ctx context.Context) ([]domain.OptionGroup, error)
	TableByToken(ctx context.Context, token string) (*domain.Table, error)
	// Tables lists every table, inactive included, with the readable QR token (Code; empty for legacy rows).
	Tables(ctx context.Context) ([]domain.Table, error)
}

type CatalogResult struct {
	Categories   []domain.MenuCategory
	Items        []domain.MenuItem
	OptionGroups []domain.OptionGroup
}

type CatalogQuery struct {
	repository CatalogRepository
}

func NewCatalogQuery(repository CatalogRepository) *CatalogQuery {
	return &CatalogQuery{repository: repository}
}

func (q *CatalogQuery) List(ctx context.Context) (CatalogResult, error) {
	categories, items, groups, err := q.repository.Catalog(ctx)
	if err != nil {
		return CatalogResult{}, err
	}
	if categories == nil {
		categories = []domain.MenuCategory{}
	}
	if items == nil {
		items = []domain.MenuItem{}
	}
	for i := range items {
		if items[i].MediaID != "" {
			items[i].ImageURL = MediaURL(items[i].MediaID, MediaCard)
			items[i].ThumbURL = MediaURL(items[i].MediaID, MediaThumb)
		}
	}
	if groups == nil {
		groups = []domain.OptionGroup{}
	}
	return CatalogResult{Categories: categories, Items: items, OptionGroups: groups}, nil
}

// AdminMasters lists every category and work group, active or not, with the
// version an edit must quote. Single read, no per-row queries.
func (q *CatalogQuery) AdminMasters(ctx context.Context) (categories []domain.MenuCategory, groups []domain.WorkGroup, err error) {
	if categories, err = q.repository.AllCategories(ctx); err != nil {
		return nil, nil, err
	}
	if groups, err = q.repository.AllWorkGroups(ctx); err != nil {
		return nil, nil, err
	}
	return categories, groups, nil
}

// AdminMenuItems lists every menu, inactive ones too (FR88), with the version
// an edit must quote.
func (q *CatalogQuery) AdminMenuItems(ctx context.Context) ([]domain.MenuItem, error) {
	items, err := q.repository.AllMenuItems(ctx)
	for i := range items {
		if items[i].MediaID != "" {
			items[i].ImageURL = MediaURL(items[i].MediaID, MediaCard)
			items[i].ThumbURL = MediaURL(items[i].MediaID, MediaThumb)
		}
	}
	return items, err
}

// AdminOptionGroups lists every option group with inactive groups and options.
func (q *CatalogQuery) AdminOptionGroups(ctx context.Context) ([]domain.OptionGroup, error) {
	return q.repository.AllOptionGroups(ctx)
}

// TableByToken resolves the QR a guest scanned. The token is matched by
// fingerprint, never stored or compared in the clear, and an inactive table is
// reported as missing so a retired QR stops working immediately.
func (q *CatalogQuery) TableByToken(ctx context.Context, token string) (domain.Table, error) {
	if token == "" {
		return domain.Table{}, ErrTableNotFound
	}
	table, err := q.repository.TableByToken(ctx, token)
	if err != nil {
		return domain.Table{}, err
	}
	if table == nil || !table.Active {
		return domain.Table{}, ErrTableNotFound
	}
	return *table, nil
}

// Tables serves the staff QR list. O(T) over cafe_tables (tens of rows), ordered by the
// unique name index; no paging needed.
func (q *CatalogQuery) Tables(ctx context.Context) ([]domain.Table, error) {
	tables, err := q.repository.Tables(ctx)
	if tables == nil {
		tables = []domain.Table{}
	}
	return tables, err
}
