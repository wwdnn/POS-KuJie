package postgres

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func TestOrderRepositoryCreatesPricedSnapshot(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedOrderTest(t, pool)
	defer cleanOrderTest(pool)
	service := application.NewOrderService(runner, NewOrderRepository(runner))
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)

	order, err := service.Create(context.Background(), application.CreateOrderCommand{
		OrderID: "order-1", CustomerSessionID: "customer-1", ServiceType: domain.DineIn, AcceptedTotalRp: 42000, Now: now,
		Items: []application.CreateOrderItem{{ItemID: "item-1", MenuID: "menu-1", Quantity: 2, OptionIDs: []string{"large"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(order.Code, "P-") || order.TotalRp != 42000 {
		t.Fatalf("order=%+v", order)
	}
	var itemName, optionName string
	var unitPrice, lineTotal int64
	if err := pool.QueryRow(context.Background(), `select i.menu_name_snapshot,i.unit_price_rp,i.total_rp,o.option_name_snapshot
		from order_items i join order_item_options o on o.order_item_id=i.id where i.order_id='order-1'`).Scan(&itemName, &unitPrice, &lineTotal, &optionName); err != nil {
		t.Fatal(err)
	}
	if itemName != "Kopi" || optionName != "Large" || unitPrice != 21000 || lineTotal != 42000 {
		t.Fatalf("item=%s option=%s unit=%d line=%d", itemName, optionName, unitPrice, lineTotal)
	}
}

func TestOrderRepositorySerializesUnpaidOrderPerCustomerSession(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedOrderTest(t, pool)
	defer cleanOrderTest(pool)
	service := application.NewOrderService(runner, NewOrderRepository(runner))
	var wait sync.WaitGroup
	errorsFound := make(chan error, 2)
	for _, orderID := range []string{"order-1", "order-2"} {
		wait.Add(1)
		go func(orderID string) {
			defer wait.Done()
			_, err := service.Create(context.Background(), application.CreateOrderCommand{
				OrderID: orderID, CustomerSessionID: "customer-1", ServiceType: domain.DineIn, AcceptedTotalRp: 18000, Now: time.Now(),
				Items: []application.CreateOrderItem{{ItemID: "item-" + orderID, MenuID: "menu-1", Quantity: 1}},
			})
			errorsFound <- err
		}(orderID)
	}
	wait.Wait()
	close(errorsFound)
	success, blocked := 0, 0
	for err := range errorsFound {
		switch {
		case err == nil:
			success++
		case errors.Is(err, application.ErrActiveUnpaidOrder):
			blocked++
		default:
			t.Fatal(err)
		}
	}
	if success != 1 || blocked != 1 {
		t.Fatalf("success=%d blocked=%d", success, blocked)
	}
}

func seedOrderTest(t *testing.T, pool dbExecutor) {
	t.Helper()
	truncateAllTest(t, pool)
	_, err := pool.Exec(context.Background(), `
		insert into cash_accounts(id,name,kind) values('drawer','Drawer','drawer');
		insert into operational_sessions(id,status,cash_account_id,opened_at,version) values('session-1','active_accepting','drawer',now(),1);
		insert into cafe_tables(id,name,qr_token_hash,version) values('table-1','Meja 1',decode('01','hex'),1);
		insert into customer_sessions(id,table_id,token_hash,expires_at) values('customer-1','table-1',decode('02','hex'),now()+interval '1 day');
		insert into menu_categories(id,name,version) values('cat-1','Kopi',1);
		insert into work_groups(id,name,version) values('bar','Bar',1);
		insert into menu_items(id,category_id,work_group_id,name,price_rp,version) values('menu-1','cat-1','bar','Kopi',18000,1);
		insert into option_groups(id,name,min_select,max_select,version) values('size','Ukuran',0,1,1);
		insert into menu_options(id,group_id,name,price_delta_rp) values('large','size','Large',3000);
		insert into menu_option_group_links(menu_id,group_id) values('menu-1','size')`)
	if err != nil {
		t.Fatal(err)
	}
}

func cleanOrderTest(pool dbExecutor) {
	pool.Exec(context.Background(), `delete from order_item_options; delete from order_items; delete from orders; delete from menu_option_group_links;
		delete from menu_options; delete from option_groups; delete from menu_items; delete from work_groups; delete from menu_categories;
		delete from customer_sessions; delete from cafe_tables; delete from operational_sessions; delete from cash_accounts`)
}
