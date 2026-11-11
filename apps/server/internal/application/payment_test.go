package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thekujie/server/internal/domain"
)

type paymentRepositoryFake struct {
	order        domain.Order
	payment      domain.Payment
	refund       domain.Refund
	queueNumber  int64
	savedOrder   domain.Order
	requirements []domain.WorkRequirement
}

func (f *paymentRepositoryFake) LockOrder(context.Context, string) (*domain.Order, error) {
	copy := f.order
	return &copy, nil
}
func (f *paymentRepositoryFake) ReferenceOwner(context.Context, string) (string, error) {
	return "", nil
}
func (f *paymentRepositoryFake) NextQueueNumber(context.Context, string) (int64, error) {
	return f.queueNumber, nil
}
func (f *paymentRepositoryFake) SavePayment(_ context.Context, payment domain.Payment) error {
	f.payment = payment
	return nil
}
func (f *paymentRepositoryFake) LockRefund(context.Context, string) (*domain.Refund, error) {
	copy := f.refund
	return &copy, nil
}
func (f *paymentRepositoryFake) CompleteIfDelivered(context.Context, string, time.Time) (bool, error) {
	return false, nil
}
func (f *paymentRepositoryFake) UpdateRefund(_ context.Context, refund domain.Refund) error {
	f.refund = refund
	return nil
}
func (f *paymentRepositoryFake) SaveRefund(_ context.Context, refund domain.Refund) error {
	f.refund = refund
	return nil
}
func (f *paymentRepositoryFake) SaveWorkRequirements(_ context.Context, requirements []domain.WorkRequirement) error {
	f.requirements = requirements
	return nil
}
func (f *paymentRepositoryFake) SaveOrder(_ context.Context, order domain.Order) error {
	f.savedOrder = order
	return nil
}

type transactionFake struct{ calls int }

func (f *transactionFake) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	f.calls++
	return fn(ctx)
}

func TestVerifyQRISStoresPaymentAndQueuesOrderAtomically(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	repository := &paymentRepositoryFake{
		order: domain.Order{ID: "order-1", OperationalSessionID: "session-1", Status: domain.OrderAwaitingVerification, Payment: domain.PaymentUnpaid, TotalRp: 18000, RemainingDueRp: 18000, Version: 1, Items: []domain.OrderItem{
			{ItemID: "coffee-1", WorkGroupID: "bar", Quantity: 2},
			{ItemID: "food-1", WorkGroupID: "kitchen", Quantity: 1},
			{ItemID: "food-2", WorkGroupID: "kitchen", Quantity: 2},
		}},
		queueNumber: 9,
	}
	transactions := &transactionFake{}
	service := NewPaymentService(transactions, repository)

	result, err := service.VerifyQRIS(context.Background(), VerifyQRISCommand{
		PaymentID: "payment-1", RefundID: "refund-1", OrderID: "order-1", ActorID: "staff-1",
		ProviderReference: "qris-1", ReceivingAccountKey: "main-qris", AmountRp: 20000, ReceivedAt: now.Add(-time.Minute), VerifiedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if transactions.calls != 1 || repository.payment.ID != "payment-1" || repository.payment.Method != "qris" || repository.payment.VerifiedByID != "staff-1" {
		t.Fatalf("transaction=%d payment=%+v", transactions.calls, repository.payment)
	}
	if result.Order.Status != domain.OrderQueued || result.Order.QueueNumber != 9 || repository.savedOrder.ID != "order-1" {
		t.Fatalf("result=%+v saved=%+v", result.Order, repository.savedOrder)
	}
	if len(result.Refunds) != 1 || result.Refunds[0].AmountRp != 2000 || repository.refund.ID != "refund-1" {
		t.Fatalf("refunds=%+v", result.Refunds)
	}
	if len(repository.requirements) != 2 || repository.requirements[0].RequiredQuantity+repository.requirements[1].RequiredQuantity != 5 {
		t.Fatalf("requirements=%+v", repository.requirements)
	}
}

func TestVerifyQRISRejectsReferenceOwnedByAnotherOrder(t *testing.T) {
	repository := &referenceConflictRepositoryFake{paymentRepositoryFake: paymentRepositoryFake{order: domain.Order{ID: "order-1", Status: domain.OrderAwaitingVerification}}}
	service := NewPaymentService(&transactionFake{}, repository)

	_, err := service.VerifyQRIS(context.Background(), VerifyQRISCommand{OrderID: "order-1", ProviderReference: "used", AmountRp: 1})
	if !errors.Is(err, ErrPaymentReferenceUsed) {
		t.Fatalf("error=%v", err)
	}
}

type referenceConflictRepositoryFake struct{ paymentRepositoryFake }

func (f *referenceConflictRepositoryFake) ReferenceOwner(context.Context, string) (string, error) {
	return "order-2", nil
}
