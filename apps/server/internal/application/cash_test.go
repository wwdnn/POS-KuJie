package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/thekujie/server/internal/domain"
)

type cashRepositoryFake struct {
	accounts  map[string]domain.CashAccount
	movements []domain.CashMovement
	transfer  domain.CashTransfer
	count     domain.CashCount
}

func (f *cashRepositoryFake) LockAccount(_ context.Context, id string) (*domain.CashAccount, error) {
	account, ok := f.accounts[id]
	if !ok {
		return nil, errors.New("account not found")
	}
	copy := account
	return &copy, nil
}
func (f *cashRepositoryFake) SaveMovement(_ context.Context, movement domain.CashMovement) error {
	f.movements = append(f.movements, movement)
	return nil
}
func (f *cashRepositoryFake) Accounts(context.Context) ([]domain.CashAccount, error) {
	return nil, nil
}

func (f *cashRepositoryFake) Movements(context.Context, string, *Cursor, int) ([]domain.CashMovement, error) {
	return f.movements, nil
}

func (f *cashRepositoryFake) MovementsForSession(context.Context, string) ([]domain.CashMovement, error) {
	return f.movements, nil
}

func (f *cashRepositoryFake) Recap(context.Context, RecapFilter) ([]AccountRecap, error) {
	return nil, nil
}
func (f *cashRepositoryFake) CreateAccount(context.Context, domain.CashAccount) error { return nil }

func (f *cashRepositoryFake) SaveTransfer(_ context.Context, transfer domain.CashTransfer) error {
	f.transfer = transfer
	return nil
}
func (f *cashRepositoryFake) TransferByID(context.Context, string) (*domain.CashTransfer, error) {
	return nil, nil
}
func (f *cashRepositoryFake) SaveCount(_ context.Context, count domain.CashCount, _ string, _ string) error {
	f.count = count
	return nil
}

func TestRecordManualCashMovementRejectsInsufficientBalance(t *testing.T) {
	repository := &cashRepositoryFake{accounts: map[string]domain.CashAccount{"drawer": {ID: "drawer", BalanceRp: 1000}}}
	service := NewCashService(&transactionFake{}, repository)
	_, err := service.RecordManualMovement(context.Background(), ManualCashMovementCommand{MovementID: "movement-1", AccountID: "drawer", Direction: "out", AmountRp: 1001, ActorID: "staff-1", ActorRole: "cashier"})
	if !errors.Is(err, ErrInsufficientCash) || len(repository.movements) != 0 {
		t.Fatalf("error=%v movements=%+v", err, repository.movements)
	}
}

func TestRecordCashTransferPersistsBothLedgerSides(t *testing.T) {
	repository := &cashRepositoryFake{accounts: map[string]domain.CashAccount{
		"drawer": {ID: "drawer", BalanceRp: 50000},
		"cafe":   {ID: "cafe", BalanceRp: 100000},
	}}
	service := NewCashService(&transactionFake{}, repository)
	now := time.Now()
	result, err := service.RecordTransfer(context.Background(), CashTransferCommand{
		TransferID: "transfer-1", OutMovementID: "movement-out", InMovementID: "movement-in",
		SourceAccountID: "drawer", DestinationAccountID: "cafe", AmountRp: 20000,
		Reason: "setor kas", ActorID: "staff-1", ActorRole: "cashier", At: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ID != "transfer-1" || len(repository.movements) != 2 || repository.movements[0].Direction != "out" || repository.movements[1].Direction != "in" {
		t.Fatalf("result=%+v movements=%+v", result, repository.movements)
	}
	if repository.movements[0].RefID != result.ID || repository.movements[1].RefID != result.ID {
		t.Fatalf("movements=%+v", repository.movements)
	}
}

func TestRecordCashCountKeepsExpectedAndDifference(t *testing.T) {
	repository := &cashRepositoryFake{accounts: map[string]domain.CashAccount{"drawer": {ID: "drawer", BalanceRp: 45000}}}
	service := NewCashService(&transactionFake{}, repository)
	result, err := service.RecordCount(context.Background(), CashCountCommand{
		CountID: "count-1", AccountID: "drawer", SessionID: "session-1", PhysicalRp: 44000,
		CountType: "closing", Reason: "selisih hitung", ActorID: "staff-1", ActorRole: "admin", At: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExpectedRp != 45000 || result.DifferenceRp != -1000 || repository.count.ID != "count-1" {
		t.Fatalf("result=%+v", result)
	}
}
