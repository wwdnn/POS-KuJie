package application

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrInvalidCash      = errors.New("invalid cash operation")
	ErrInsufficientCash = errors.New("insufficient cash balance")
	ErrAccountExists    = errors.New("cash account already exists")
)

type CashRepository interface {
	LockAccount(context.Context, string) (*domain.CashAccount, error)
	SaveMovement(context.Context, domain.CashMovement) error
	SaveTransfer(context.Context, domain.CashTransfer) error
	TransferByID(context.Context, string) (*domain.CashTransfer, error)
	SaveCount(context.Context, domain.CashCount, string, string) error
	Accounts(context.Context) ([]domain.CashAccount, error)
	Movements(ctx context.Context, accountID string, after *Cursor, limit int) ([]domain.CashMovement, error)
	MovementsForSession(ctx context.Context, sessionID string) ([]domain.CashMovement, error)
	Recap(ctx context.Context, filter RecapFilter) ([]AccountRecap, error)
	CreateAccount(ctx context.Context, account domain.CashAccount) error
}

type ManualCashMovementCommand struct {
	MovementID string
	AccountID  string
	SessionID  string
	Direction  string
	AmountRp   int64
	Reason     string
	ActorID    string
	ActorRole  string
	At         time.Time
}

type CashTransferCommand struct {
	TransferID           string
	OutMovementID        string
	InMovementID         string
	SourceAccountID      string
	DestinationAccountID string
	SessionID            string
	AmountRp             int64
	Reason               string
	ActorID              string
	ActorRole            string
	At                   time.Time
}

type CashCountCommand struct {
	CountID    string
	AccountID  string
	SessionID  string
	PhysicalRp int64
	CountType  string
	Reason     string
	ActorID    string
	ActorRole  string
	At         time.Time
}

type CashService struct {
	transactions TransactionRunner
	repository   CashRepository
}

func NewCashService(transactions TransactionRunner, repository CashRepository) *CashService {
	return &CashService{transactions: transactions, repository: repository}
}

// Accounts and Movements are the read paths behind the cash screens. They take
// no locks: an admin refreshing the ledger must never block a cashier taking
// money at the counter.
func (s *CashService) Accounts(ctx context.Context) (result []domain.CashAccount, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.Accounts(ctx)
		return err
	})
	return result, err
}

// Movements pages the ledger newest first. It reads limit+1 rows to learn
// whether another page exists without a count query.
func (s *CashService) Movements(ctx context.Context, accountID string, after *Cursor, limit int) (rows []domain.CashMovement, next *Cursor, err error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		rows, err = s.repository.Movements(ctx, accountID, after, limit+1)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		next = &Cursor{At: rows[limit-1].OccurredAt, ID: rows[limit-1].ID}
	}
	return rows, next, nil
}

func (s *CashService) MovementsForSession(ctx context.Context, sessionID string) (result []domain.CashMovement, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.MovementsForSession(ctx, sessionID)
		return err
	})
	return result, err
}

func (s *CashService) RecordManualMovement(ctx context.Context, command ManualCashMovementCommand) (result domain.CashMovement, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if command.MovementID == "" || command.AccountID == "" || command.ActorID == "" || command.AmountRp <= 0 || (command.Direction != "in" && command.Direction != "out") {
			return ErrInvalidCash
		}
		account, err := s.repository.LockAccount(ctx, command.AccountID)
		if err != nil {
			return err
		}
		if command.Direction == "out" && account.BalanceRp < command.AmountRp {
			return ErrInsufficientCash
		}
		result = domain.CashMovement{ID: command.MovementID, AccountID: command.AccountID, SessionID: command.SessionID, Direction: command.Direction, AmountRp: command.AmountRp, Kind: "manual_" + command.Direction, Reason: command.Reason, RecordedBy: command.ActorID, Role: command.ActorRole, OccurredAt: command.At, CreatedAt: command.At}
		return s.repository.SaveMovement(ctx, result)
	})
	return result, err
}

func (s *CashService) RecordTransfer(ctx context.Context, command CashTransferCommand) (result domain.CashTransfer, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if command.TransferID == "" || command.OutMovementID == "" || command.InMovementID == "" || command.SourceAccountID == "" || command.DestinationAccountID == "" || command.SourceAccountID == command.DestinationAccountID || command.ActorID == "" || command.AmountRp <= 0 {
			return ErrInvalidCash
		}
		// A tablet resending after a dropped reply must not move money twice.
		if existing, err := s.repository.TransferByID(ctx, command.TransferID); err != nil {
			return err
		} else if existing != nil {
			result = *existing
			return nil
		}
		ids := []string{command.SourceAccountID, command.DestinationAccountID}
		sort.Strings(ids)
		accounts := make(map[string]*domain.CashAccount, 2)
		for _, id := range ids {
			account, err := s.repository.LockAccount(ctx, id)
			if err != nil {
				return err
			}
			accounts[id] = account
		}
		if accounts[command.SourceAccountID].BalanceRp < command.AmountRp {
			return ErrInsufficientCash
		}
		result = domain.CashTransfer{ID: command.TransferID, SourceID: command.SourceAccountID, DestID: command.DestinationAccountID, AmountRp: command.AmountRp, Reason: command.Reason, RecordedBy: command.ActorID, Role: command.ActorRole, CreatedAt: command.At}
		if err := s.repository.SaveTransfer(ctx, result); err != nil {
			return err
		}
		for _, movement := range []domain.CashMovement{
			{ID: command.OutMovementID, AccountID: command.SourceAccountID, SessionID: command.SessionID, Direction: "out", AmountRp: command.AmountRp, Kind: "transfer", Reason: command.Reason, RefID: command.TransferID, RecordedBy: command.ActorID, Role: command.ActorRole, OccurredAt: command.At, CreatedAt: command.At},
			{ID: command.InMovementID, AccountID: command.DestinationAccountID, SessionID: command.SessionID, Direction: "in", AmountRp: command.AmountRp, Kind: "transfer", Reason: command.Reason, RefID: command.TransferID, RecordedBy: command.ActorID, Role: command.ActorRole, OccurredAt: command.At, CreatedAt: command.At},
		} {
			if err := s.repository.SaveMovement(ctx, movement); err != nil {
				return err
			}
		}
		return nil
	})
	return result, err
}

func (s *CashService) RecordCount(ctx context.Context, command CashCountCommand) (result domain.CashCount, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if command.CountID == "" || command.AccountID == "" || command.ActorID == "" || command.PhysicalRp < 0 || command.CountType == "" {
			return ErrInvalidCash
		}
		account, err := s.repository.LockAccount(ctx, command.AccountID)
		if err != nil {
			return err
		}
		result = domain.CashCount{ID: command.CountID, AccountID: command.AccountID, SessionID: command.SessionID, PhysicalRp: command.PhysicalRp, ExpectedRp: account.BalanceRp, DifferenceRp: command.PhysicalRp - account.BalanceRp, Reason: command.Reason, CountedBy: command.ActorID, CreatedAt: command.At}
		if result.DifferenceRp != 0 && command.Reason == "" {
			return ErrInvalidCash
		}
		return s.repository.SaveCount(ctx, result, command.CountType, command.ActorRole)
	})
	return result, err
}
