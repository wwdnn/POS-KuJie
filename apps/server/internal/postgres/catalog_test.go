package postgres

import (
	"context"
	"testing"
)

func TestCatalogRepositoryReadsSnapshot(t *testing.T) {
	_, pool := openTransactionTest(t)
	ctx := context.Background()
	defer pool.Exec(ctx, "delete from menu_option_group_links; delete from menu_options; delete from option_groups; delete from menu_items; delete from work_groups; delete from menu_categories")
	_, err := pool.Exec(ctx, `
		insert into menu_categories(id,name,display_order,version) values ('cat-1','Kopi',1,1);
		insert into work_groups(id,name,display_order,version) values ('bar','Bar',1,1);
		insert into menu_items(id,category_id,work_group_id,name,price_rp,display_order,version)
		values ('menu-1','cat-1','bar','Kopi Susu',18000,1,1);
		insert into option_groups(id,name,min_select,max_select,version) values ('size','Ukuran',1,1,1);
		insert into menu_options(id,group_id,name,price_delta_rp,display_order) values ('large','size','Large',3000,1);
		insert into menu_option_group_links(menu_id,group_id,display_order) values ('menu-1','size',1)`)
	if err != nil {
		t.Fatal(err)
	}

	repository := NewCatalogRepository(pool)
	categories, items, groups, err := repository.Catalog(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(categories) != 1 || categories[0].ID != "cat-1" {
		t.Fatalf("categories=%+v", categories)
	}
	if len(items) != 1 || len(items[0].OptionGroupIDs) != 1 || items[0].OptionGroupIDs[0] != "size" {
		t.Fatalf("items=%+v", items)
	}
	if len(groups) != 1 || !groups[0].Required || len(groups[0].Options) != 1 || groups[0].Options[0].PriceRp != 3000 {
		t.Fatalf("groups=%+v", groups)
	}
}
