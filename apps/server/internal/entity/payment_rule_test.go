package entity

import (
	"errors"
	"testing"
	"time"
)

func TestApplyVerifiedPaymentQueuesFullyPaidOrder(t *testing.T) {
	now := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	order := OrderView{ID: "order-1", Status: OrderAwaitingVerification, Payment: PaymentUnpaid, TotalRp: 18000, RemainingDueRp: 18000, Version: 1}

	refundRp, err := order.ApplyVerifiedPayment(18000, 7, now)
	if err != nil {
		t.Fatal(err)
	}
	if refundRp != 0 || order.PaidRp != 18000 || order.RemainingDueRp != 0 || order.Payment != PaymentVerified || order.Status != OrderQueued || order.QueueNumber != 7 || order.Version != 2 {
		t.Fatalf("order=%+v refund=%d", order, refundRp)
	}
}

func TestApplyVerifiedPaymentKeepsPartialOrderUnqueued(t *testing.T) {
	order := OrderView{ID: "order-1", Status: OrderAwaitingVerification, Payment: PaymentUnpaid, TotalRp: 18000, RemainingDueRp: 18000, Version: 1}

	refundRp, err := order.ApplyVerifiedPayment(8000, 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if refundRp != 0 || order.PaidRp != 8000 || order.RemainingDueRp != 10000 || order.Payment != PaymentPartial || order.Status != OrderAwaitingVerification || order.QueueNumber != 0 {
		t.Fatalf("order=%+v refund=%d", order, refundRp)
	}
}

func TestApplyVerifiedPaymentReportsOverpayment(t *testing.T) {
	order := OrderView{ID: "order-1", Status: OrderAwaitingVerification, Payment: PaymentUnpaid, TotalRp: 18000, RemainingDueRp: 18000, Version: 1}

	refundRp, err := order.ApplyVerifiedPayment(20000, 3, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if refundRp != 2000 || order.PaidRp != 20000 || order.RemainingDueRp != 0 || order.Status != OrderQueued {
		t.Fatalf("order=%+v refund=%d", order, refundRp)
	}
}

func TestApplyVerifiedPaymentRejectsInvalidStateAndAmount(t *testing.T) {
	order := OrderView{Status: OrderAwaitingPayment, TotalRp: 18000}
	if _, err := order.ApplyVerifiedPayment(18000, 1, time.Now()); !errors.Is(err, ErrOrderNotAwaitingVerification) {
		t.Fatalf("state error=%v", err)
	}
	order.Status = OrderAwaitingVerification
	if _, err := order.ApplyVerifiedPayment(0, 1, time.Now()); !errors.Is(err, ErrInvalidPaymentAmount) {
		t.Fatalf("amount error=%v", err)
	}
}
