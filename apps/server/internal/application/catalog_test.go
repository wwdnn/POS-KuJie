package application

import (
	"context"
	"reflect"
	"testing"

	"github.com/thekujie/server/internal/domain"
)

type catalogFake struct {
	categories []domain.MenuCategory
	items      []domain.MenuItem
	groups     []domain.OptionGroup
	err        error
}

func (f catalogFake) TableByToken(context.Context, string) (*domain.Table, error) {
	return nil, nil
}

func (f catalogFake) Catalog(context.Context) ([]domain.MenuCategory, []domain.MenuItem, []domain.OptionGroup, error) {
	return f.categories, f.items, f.groups, f.err
}

func (f catalogFake) AllCategories(context.Context) ([]domain.MenuCategory, error) {
	return f.categories, f.err
}

func (f catalogFake) AllWorkGroups(context.Context) ([]domain.WorkGroup, error) {
	return nil, f.err
}

func TestCatalogQueryReturnsRepositorySnapshot(t *testing.T) {
	want := domain.MenuItem{ID: "menu-1", Name: "Kopi", Active: true, Available: true}
	query := NewCatalogQuery(catalogFake{items: []domain.MenuItem{want}})

	result, err := query.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Items) != 1 || !reflect.DeepEqual(result.Items[0], want) {
		t.Fatalf("items=%+v", result.Items)
	}
	if result.Categories == nil || result.OptionGroups == nil {
		t.Fatal("empty collections must be non-nil")
	}
}
