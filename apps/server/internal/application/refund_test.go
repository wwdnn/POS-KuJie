package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thekujie/server/internal/domain"
)

type refundRepositoryFake struct {
	refund       domain.Refund
	account      domain.CashAccount
	disbursement domain.RefundDisbursement
	movement     domain.CashMovement
	savedRefund  domain.Refund
}

func (f *refundRepositoryFake) LockRefund(context.Context, string) (*domain.Refund, error) {
	copy := f.refund
	return &copy, nil
}
func (f *refundRepositoryFake) LockCashAccount(context.Context, string) (*domain.CashAccount, error) {
	copy := f.account
	return &copy, nil
}
func (f *refundRepositoryFake) SaveRefundDisbursement(_ context.Context, value domain.RefundDisbursement) error {
	f.disbursement = value
	return nil
}
func (f *refundRepositoryFake) SaveRefundCashMovement(_ context.Context, value domain.CashMovement, _ string) error {
	f.movement = value
	return nil
}
func (f *refundRepositoryFake) SaveCompletedRefund(_ context.Context, value domain.Refund) error {
	f.savedRefund = value
	return nil
}

func TestCompleteCashRefundPersistsDisbursementAndDrawerMovement(t *testing.T) {
	repository := &refundRepositoryFake{
		refund:  domain.Refund{ID: "refund-1", OrderID: "order-1", AmountRp: 20000, Status: "pending_return"},
		account: domain.CashAccount{ID: "drawer", BalanceRp: 50000},
	}
	service := NewRefundService(&transactionFake{}, repository)
	now := time.Now()
	result, err := service.Complete(context.Background(), CompleteRefundCommand{
		DisbursementID: "disbursement-1", MovementID: "movement-1", RefundID: "refund-1", Method: "cash",
		CashAccountID: "drawer", SessionID: "session-1", ActorID: "staff-1", ActorRole: "cashier", At: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "done" || !result.MarkedDone || repository.disbursement.AmountRp != 20000 || repository.movement.Direction != "out" || repository.movement.RefID != "disbursement-1" {
		t.Fatalf("result=%+v disbursement=%+v movement=%+v", result, repository.disbursement, repository.movement)
	}
}

func TestCompleteCashRefundRejectsInsufficientDrawerBalance(t *testing.T) {
	repository := &refundRepositoryFake{
		refund:  domain.Refund{ID: "refund-1", AmountRp: 20000, Status: "pending_return"},
		account: domain.CashAccount{ID: "drawer", BalanceRp: 19999},
	}
	service := NewRefundService(&transactionFake{}, repository)
	_, err := service.Complete(context.Background(), CompleteRefundCommand{DisbursementID: "d-1", MovementID: "m-1", RefundID: "refund-1", Method: "cash", CashAccountID: "drawer", ActorID: "staff-1", ActorRole: "cashier"})
	if !errors.Is(err, ErrInsufficientCash) || repository.disbursement.ID != "" {
		t.Fatalf("error=%v disbursement=%+v", err, repository.disbursement)
	}
}

func TestCompleteQRISRefundRequiresReferenceWithoutCashMovement(t *testing.T) {
	repository := &refundRepositoryFake{refund: domain.Refund{ID: "refund-1", AmountRp: 20000, Status: "pending_return"}}
	service := NewRefundService(&transactionFake{}, repository)
	_, err := service.Complete(context.Background(), CompleteRefundCommand{DisbursementID: "d-1", RefundID: "refund-1", Method: "qris", Reference: "qris-return-1", ActorID: "staff-1", ActorRole: "cashier"})
	if err != nil {
		t.Fatal(err)
	}
	if repository.disbursement.Reference != "qris-return-1" || repository.movement.ID != "" {
		t.Fatalf("disbursement=%+v movement=%+v", repository.disbursement, repository.movement)
	}
}
