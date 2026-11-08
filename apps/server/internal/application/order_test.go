package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thekujie/server/internal/domain"
)

type orderRepositoryFake struct {
	menu   domain.MenuItem
	option domain.OrderOption
	saved  domain.Order
}

func (f *orderRepositoryFake) LockOpenSession(context.Context) (domain.OperationalSession, error) {
	return domain.OperationalSession{ID: "session-1", Status: domain.ActiveAccepting}, nil
}
func (f *orderRepositoryFake) LockCustomerSession(context.Context, string) (string, error) {
	return "table-1", nil
}
func (f *orderRepositoryFake) ActiveUnpaidOrder(context.Context, string) (string, error) {
	return "", nil
}
func (f *orderRepositoryFake) ExistingOrder(context.Context, string, string) (*domain.Order, error) {
	return nil, nil
}
func (f *orderRepositoryFake) Menu(context.Context, string) (*domain.MenuItem, error) {
	copy := f.menu
	return &copy, nil
}
func (f *orderRepositoryFake) Option(context.Context, string, string) (*domain.OrderOption, error) {
	copy := f.option
	return &copy, nil
}
func (f *orderRepositoryFake) ValidateOptionSelection(context.Context, string, map[string]int) error {
	return nil
}
func (f *orderRepositoryFake) TakeawayFee(context.Context) (int64, error)    { return 3500, nil }
func (f *orderRepositoryFake) NextOrderCode(context.Context) (string, error) { return "P-00001", nil }
func (f *orderRepositoryFake) SaveOrder(_ context.Context, order domain.Order) error {
	f.saved = order
	return nil
}

func TestCreateOrderPricesAndSnapshotsCatalog(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	repository := &orderRepositoryFake{
		menu:   domain.MenuItem{ID: "menu-1", Name: "Kopi", WorkGroupID: "bar", PriceRp: 18000, Active: true, Available: true},
		option: domain.OrderOption{GroupID: "size", OptionID: "large", Name: "Large", PriceRp: 3000},
	}
	service := NewOrderService(&transactionFake{}, repository)

	order, err := service.Create(context.Background(), CreateOrderCommand{
		OrderID: "order-1", CustomerSessionID: "customer-1", ServiceType: domain.DineIn,
		AcceptedTotalRp: 42000, Now: now,
		Items: []CreateOrderItem{{ItemID: "item-1", MenuID: "menu-1", Quantity: 2, OptionIDs: []string{"large"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if order.Code != "P-00001" || order.TotalRp != 42000 || order.RemainingDueRp != 42000 || order.Checkout.DeadlineAt != now.Add(15*time.Minute) {
		t.Fatalf("order=%+v", order)
	}
	if len(order.Items) != 1 || order.Items[0].Name != "Kopi" || order.Items[0].UnitPriceRp != 21000 || len(order.Items[0].Options) != 1 {
		t.Fatalf("items=%+v", order.Items)
	}
}

func TestCreateOrderRequiresAcceptedServerTotal(t *testing.T) {
	repository := &orderRepositoryFake{menu: domain.MenuItem{ID: "menu-1", PriceRp: 18000, Active: true, Available: true}}
	service := NewOrderService(&transactionFake{}, repository)
	_, err := service.Create(context.Background(), CreateOrderCommand{
		OrderID: "order-1", CustomerSessionID: "customer-1", ServiceType: domain.DineIn, AcceptedTotalRp: 1,
		Items: []CreateOrderItem{{ItemID: "item-1", MenuID: "menu-1", Quantity: 1}},
	})
	if !errors.Is(err, ErrRepriceRequired) {
		t.Fatalf("error=%v", err)
	}
	if repository.saved.ID != "" {
		t.Fatal("repriced order must not be saved")
	}
}

func TestCreateOrderRejectsNonTableServiceType(t *testing.T) {
	repository := &orderRepositoryFake{menu: domain.MenuItem{ID: "menu-1", PriceRp: 18000, Active: true, Available: true}}
	service := NewOrderService(&transactionFake{}, repository)
	for _, kind := range []domain.ServiceType{"reserve", "", "foo"} {
		_, err := service.Create(context.Background(), CreateOrderCommand{
			OrderID: "order-1", CustomerSessionID: "customer-1", ServiceType: kind, AcceptedTotalRp: 18000,
			Items: []CreateOrderItem{{ItemID: "item-1", MenuID: "menu-1", Quantity: 1}},
		})
		if !errors.Is(err, ErrInvalidOrder) {
			t.Fatalf("service_type %q: error=%v", kind, err)
		}
	}
}
