package application

import (
	"context"
	"time"

	"github.com/thekujie/server/internal/domain"
)

// MaxRecapSpan bounds a recap range so one request cannot scan years of ledger.
const MaxRecapSpan = 366 * 24 * time.Hour

type RecapFilter struct {
	From, To  time.Time // [From, To)
	SessionID string    // set: only this shift's entries, From/To ignored
}

// AccountRecap is one money place over the period (FR59, FR76).
type AccountRecap struct {
	AccountID     string `json:"account_id"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	OpeningRp     int64  `json:"opening_rp"` // balance before From + opening floats inside the period
	InRp          int64  `json:"in_rp"`      // all incoming except opening floats
	OutRp         int64  `json:"out_rp"`
	ExpectedRp    int64  `json:"expected_rp"`   // opening + in - out
	CountedRp     *int64 `json:"counted_rp"`    // latest physical count in the period, nil if none
	DifferenceRp  int64  `json:"difference_rp"` // sum of count differences recorded in the period
	CountCount    int    `json:"count_count"`
	MovementCount int    `json:"movement_count"`
}

type CashRecap struct {
	From         time.Time      `json:"from"`
	To           time.Time      `json:"to"`
	SessionID    string         `json:"operational_session_id,omitempty"`
	Accounts     []AccountRecap `json:"accounts"`
	OpeningRp    int64          `json:"opening_rp"`
	InRp         int64          `json:"in_rp"`
	OutRp        int64          `json:"out_rp"`
	ExpectedRp   int64          `json:"expected_rp"`
	DifferenceRp int64          `json:"difference_rp"`
}

// Recap sums the ledger once per request (three grouped queries, no per-row
// work). The result is a read: it never locks an account.
func (s *CashService) Recap(ctx context.Context, filter RecapFilter) (result CashRecap, err error) {
	if filter.SessionID == "" && (!filter.From.Before(filter.To) || filter.To.Sub(filter.From) > MaxRecapSpan) {
		return result, ErrInvalidCash
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		accounts, err := s.repository.Recap(ctx, filter)
		if err != nil {
			return err
		}
		result = CashRecap{From: filter.From, To: filter.To, SessionID: filter.SessionID, Accounts: accounts}
		for i := range accounts {
			accounts[i].ExpectedRp = accounts[i].OpeningRp + accounts[i].InRp - accounts[i].OutRp
			result.OpeningRp += accounts[i].OpeningRp
			result.InRp += accounts[i].InRp
			result.OutRp += accounts[i].OutRp
			result.ExpectedRp += accounts[i].ExpectedRp
			result.DifferenceRp += accounts[i].DifferenceRp
		}
		return nil
	})
	return result, err
}

type CreateCashAccountCommand struct {
	AccountID, Name, Kind string
	OpeningRp             int64
	ActorID, ActorRole    string
	At                    time.Time
}

// CreateAccount adds a money place (FR108). A starting balance becomes an
// "opening" ledger entry, so the balance stays derived from entries only.
func (s *CashService) CreateAccount(ctx context.Context, c CreateCashAccountCommand) (result domain.CashAccount, err error) {
	if c.AccountID == "" || c.Name == "" || len(c.Name) > 100 || c.OpeningRp < 0 || c.ActorID == "" ||
		(c.Kind != "bank" && c.Kind != "wallet" && c.Kind != "cafe") {
		return result, ErrInvalidCash
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repository.CreateAccount(ctx, domain.CashAccount{ID: c.AccountID, Name: c.Name, Kind: c.Kind, Version: 1}); err != nil {
			return err
		}
		if c.OpeningRp > 0 {
			if err := s.repository.SaveMovement(ctx, domain.CashMovement{ID: c.AccountID + "-opening", AccountID: c.AccountID, Direction: "in",
				AmountRp: c.OpeningRp, Kind: "opening", Reason: "saldo awal", RecordedBy: c.ActorID, Role: c.ActorRole, OccurredAt: c.At, CreatedAt: c.At}); err != nil {
				return err
			}
		}
		result = domain.CashAccount{ID: c.AccountID, Name: c.Name, Kind: c.Kind, BalanceRp: c.OpeningRp, Version: 1}
		return nil
	})
	return result, err
}
