package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

// Takeaway fee follows cash_settings (same source as cash sales), not a constant.
func TestOrderUsesLiveTakeawayFee(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedOrderTest(t, pool)
	defer cleanOrderTest(pool)
	pool.Exec(context.Background(), `update cash_settings set takeaway_fee_rp=3500 where id=true`)
	defer pool.Exec(context.Background(), `update cash_settings set takeaway_fee_rp=$1 where id=true`, domain.TakeawayFeeRp)
	service := application.NewOrderService(runner, NewOrderRepository(runner))
	order, err := service.Create(context.Background(), application.CreateOrderCommand{
		OrderID: "order-fee", CustomerSessionID: "customer-1", ServiceType: domain.Takeaway, AcceptedTotalRp: 45500, Now: time.Now(),
		Items: []application.CreateOrderItem{{ItemID: "item-1", MenuID: "menu-1", Quantity: 2, OptionIDs: []string{"large"}}},
	})
	if err != nil || order.TakeawayFeeRp != 3500 || order.TotalRp != 45500 {
		t.Fatalf("order=%+v err=%v", order, err)
	}
}

func TestOrderRejectsQuantityAndNotesOverLimit(t *testing.T) {
	runner, pool := openTransactionTest(t)
	seedOrderTest(t, pool)
	defer cleanOrderTest(pool)
	service := application.NewOrderService(runner, NewOrderRepository(runner))
	for name, item := range map[string]application.CreateOrderItem{
		"quantity": {ItemID: "item-1", MenuID: "menu-1", Quantity: domain.MaxItemQuantity + 1},
		"notes":    {ItemID: "item-1", MenuID: "menu-1", Quantity: 1, Notes: strings.Repeat("é", domain.MaxItemNotes+1)},
	} {
		_, err := service.Create(context.Background(), application.CreateOrderCommand{OrderID: "order-" + name, CustomerSessionID: "customer-1", ServiceType: domain.DineIn, Now: time.Now(), Items: []application.CreateOrderItem{item}})
		if !errors.Is(err, application.ErrInvalidOrder) {
			t.Fatalf("%s: err=%v", name, err)
		}
	}
	if _, err := service.Create(context.Background(), application.CreateOrderCommand{OrderID: "order-ok", CustomerSessionID: "customer-1", ServiceType: domain.DineIn, Now: time.Now(), AcceptedTotalRp: 21000 * domain.MaxItemQuantity,
		Items: []application.CreateOrderItem{{ItemID: "item-1", MenuID: "menu-1", Quantity: domain.MaxItemQuantity, OptionIDs: []string{"large"}, Notes: strings.Repeat("é", domain.MaxItemNotes)}}}); err != nil {
		t.Fatalf("at limit: %v", err)
	}
}
