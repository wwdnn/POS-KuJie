package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thekujie/server/internal/domain"
)

type fulfillmentRepositoryFake struct {
	requirement      domain.WorkRequirement
	allDelivered     bool
	record           domain.FulfillmentRecord
	savedRequirement domain.WorkRequirement
	savedOrder       domain.Order
	orderLocks       int
}

func (f *fulfillmentRepositoryFake) LockOrder(context.Context, string) error {
	f.orderLocks++
	return nil
}
func (f *fulfillmentRepositoryFake) LockRequirement(context.Context, string, string) (*domain.WorkRequirement, error) {
	copy := f.requirement
	return &copy, nil
}
func (f *fulfillmentRepositoryFake) SaveRecord(_ context.Context, record domain.FulfillmentRecord) error {
	f.record = record
	return nil
}
func (f *fulfillmentRepositoryFake) SaveRequirement(_ context.Context, requirement domain.WorkRequirement) error {
	f.savedRequirement = requirement
	return nil
}
func (f *fulfillmentRepositoryFake) AllRequirementsDelivered(context.Context, string) (bool, error) {
	return f.allDelivered, nil
}
func (f *fulfillmentRepositoryFake) CompleteOrder(_ context.Context, orderID string, at time.Time) (domain.Order, error) {
	f.savedOrder = domain.Order{ID: orderID, Status: domain.OrderCompleted}
	return f.savedOrder, nil
}

func TestRecordProductionUpdatesRequirementAtomically(t *testing.T) {
	repository := &fulfillmentRepositoryFake{requirement: domain.WorkRequirement{ID: "order-1/bar", OrderID: "order-1", GroupID: "bar", Status: "pending", RequiredQuantity: 3, CompletedQuantity: 1, Version: 2}}
	service := NewFulfillmentService(&transactionFake{}, repository)

	result, err := service.RecordProduction(context.Background(), RecordProductionCommand{
		RecordID: "record-1", OrderID: "order-1", GroupID: "bar", ActorID: "staff-1", Quantity: 2, ExpectedVersion: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.CompletedQuantity != 3 || result.Status != "completed" || result.Version != 3 {
		t.Fatalf("result=%+v", result)
	}
	if repository.record.Kind != "production" || repository.record.Quantity != 2 || repository.savedRequirement.Version != 3 {
		t.Fatalf("record=%+v requirement=%+v", repository.record, repository.savedRequirement)
	}
}

func TestRecordProductionRejectsOverproduction(t *testing.T) {
	repository := &fulfillmentRepositoryFake{requirement: domain.WorkRequirement{ID: "order-1/bar", RequiredQuantity: 2, CompletedQuantity: 1, Version: 1}}
	service := NewFulfillmentService(&transactionFake{}, repository)
	_, err := service.RecordProduction(context.Background(), RecordProductionCommand{OrderID: "order-1", GroupID: "bar", Quantity: 2, ExpectedVersion: 1})
	if !errors.Is(err, ErrFulfillmentConflict) {
		t.Fatalf("error=%v", err)
	}
	if repository.record.ID != "" {
		t.Fatal("invalid production persisted")
	}
}

func TestRecordDeliveryCompletesOrderAfterLastGroup(t *testing.T) {
	repository := &fulfillmentRepositoryFake{
		requirement:  domain.WorkRequirement{ID: "order-1/bar", OrderID: "order-1", GroupID: "bar", Status: "completed", RequiredQuantity: 2, CompletedQuantity: 2, Version: 3},
		allDelivered: true,
	}
	service := NewFulfillmentService(&transactionFake{}, repository)
	result, err := service.RecordDelivery(context.Background(), RecordDeliveryCommand{
		RecordID: "delivery-1", OrderID: "order-1", GroupID: "bar", ActorID: "staff-1", ExpectedVersion: 3, At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Requirement.Status != "delivered" || result.Requirement.DeliveredQuantity != 2 || result.Order.Status != domain.OrderCompleted || repository.orderLocks != 1 {
		t.Fatalf("result=%+v locks=%d", result, repository.orderLocks)
	}
}
