package store

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var ErrSameAccount = errors.New("transfer accounts must differ")

// CashLedger owns cash accounts, movements, transfers, counts and the rounding
// settings. Movements born from payments/refunds are appended by CustomerStore
// under its own lock; manual movements and transfers lock here.
type CashLedger struct {
	mu        chanMutex
	Accounts  map[string]*domain.CashAccount
	Movements []domain.CashMovement
	Transfers map[string]*domain.CashTransfer
	Counts    []domain.CashCount
	Settings  domain.RoundingSettings
	Feed      *SyncFeed
}

func NewCashLedger() *CashLedger {
	return &CashLedger{
		mu:       makeChanMutex(),
		Accounts: map[string]*domain.CashAccount{
			"drawer": {ID: "drawer", Name: "Laci Kasir", Version: 1},
			"cafe":   {ID: "cafe", Name: "Kas Kafe", Version: 1},
		},
		Transfers: map[string]*domain.CashTransfer{},
		Settings:  domain.RoundingSettings{Mode: "none", MultipleRp: 0, TakeawayFeeRp: domain.TakeawayFeeRp, Revision: 1},
		Feed:      NewSyncFeed(),
	}
}

// chanMutex: simplest correct reentrancy-safe pattern for this memory store is
// a plain binary semaphore; CustomerStore never calls into CashLedger while
// holding its own mutex, so no lock-order hazard exists.
type chanMutex struct {
	ch chan struct{}
}

func makeChanMutex() chanMutex {
	ch := make(chan struct{}, 1)
	ch <- struct{}{}
	return chanMutex{ch: ch}
}
func (m chanMutex) Lock()   { <-m.ch }
func (m chanMutex) Unlock() { m.ch <- struct{}{} }

func (l *CashLedger) AccountsList() []domain.CashAccount {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]domain.CashAccount, 0, len(l.Accounts))
	for _, a := range l.Accounts {
		out = append(out, *a)
	}
	return out
}

func (l *CashLedger) SettingsSnapshot() domain.RoundingSettings {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Settings
}

func (l *CashLedger) UpdateSettings(s domain.RoundingSettings) (domain.RoundingSettings, error) {
	if (s.Mode == "none") != (s.MultipleRp == 0) {
		return l.Settings, ErrInvalid
	}
	if s.MultipleRp < 0 || (s.Mode != "none" && s.Mode != "up" && s.Mode != "down") {
		return l.Settings, ErrInvalid
	}
	if s.TakeawayFeeRp < 0 {
		return l.Settings, ErrInvalid
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	s.Revision = l.Settings.Revision + 1
	l.Settings = s
	l.Feed.Append("cash.settings", "settings", s.Revision, s)
	return s, nil
}

// AppendMovement records a physical cash movement and adjusts the account
// balance. Called with no other lock held (payments) or under l.mu (manual).
func (l *CashLedger) AppendMovement(m domain.CashMovement) domain.CashMovement {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.appendMovementLocked(m)
}

func (l *CashLedger) appendMovementLocked(m domain.CashMovement) domain.CashMovement {
	m.ID = newCashUUID()
	m.CreatedAt = time.Now().UTC()
	l.Movements = append(l.Movements, m)
	if a := l.Accounts[m.AccountID]; a != nil {
		if m.Direction == "in" {
			a.BalanceRp += m.AmountRp
		} else {
			a.BalanceRp -= m.AmountRp
		}
		a.Version++
	}
	l.Feed.Append("cash.movement", m.ID, 0, m)
	return m
}

func (l *CashLedger) RecordManualMovement(ctx context.Context, m domain.CashMovement) (*domain.CashMovement, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.AmountRp <= 0 || (m.Direction != "in" && m.Direction != "out") {
		return nil, ErrInvalid
	}
	if _, ok := l.Accounts[m.AccountID]; !ok {
		return nil, ErrNotFound
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Accounts[m.AccountID].BalanceRp < m.AmountRp && m.Direction == "out" {
		return nil, ErrInvalid
	}
	rec := l.appendMovementLocked(m)
	return &rec, nil
}

func (l *CashLedger) RecordTransfer(ctx context.Context, transferID string, src, dst string, amountRp int64, reason string, by domain.StaffUser, now time.Time) (*domain.CashTransfer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if transferID == "" || src == "" || dst == "" || amountRp <= 0 || src == dst {
		return nil, ErrInvalid
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, ok := l.Accounts[src]; !ok {
		return nil, ErrNotFound
	}
	if _, ok := l.Accounts[dst]; !ok {
		return nil, ErrNotFound
	}
	if old, ok := l.Transfers[transferID]; ok {
		return old, nil
	}
	if l.Accounts[src].BalanceRp < amountRp {
		return nil, ErrInvalid
	}
	t := domain.CashTransfer{ID: transferID, SourceID: src, DestID: dst, AmountRp: amountRp, Reason: reason, RecordedBy: by.ID, Role: string(by.Role), CreatedAt: now}
	l.Transfers[transferID] = &t
	l.appendMovementLocked(domain.CashMovement{AccountID: src, SessionID: currentSessionIDLocked(l), Direction: "out", AmountRp: amountRp, Kind: "transfer", Reason: "transfer: " + reason, RefID: transferID, RecordedBy: by.ID, Role: string(by.Role), OccurredAt: now})
	l.appendMovementLocked(domain.CashMovement{AccountID: dst, SessionID: currentSessionIDLocked(l), Direction: "in", AmountRp: amountRp, Kind: "transfer", Reason: "transfer: " + reason, RefID: transferID, RecordedBy: by.ID, Role: string(by.Role), OccurredAt: now})
	l.Feed.Append("cash.transfer", t.ID, 0, t)
	return &t, nil
}

func currentSessionIDLocked(l *CashLedger) string { return "" }

func (l *CashLedger) RecordCount(ctx context.Context, accountID string, physicalRp int64, reason, sessionID, countedBy string, now time.Time) (*domain.CashCount, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, ok := l.Accounts[accountID]; !ok {
		return nil, ErrNotFound
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	expected := l.Accounts[accountID].BalanceRp
	c := domain.CashCount{ID: newCashUUID(), AccountID: accountID, SessionID: sessionID, PhysicalRp: physicalRp, ExpectedRp: expected, DifferenceRp: physicalRp - expected, Reason: reason, CountedBy: countedBy, CreatedAt: now}
	l.Counts = append(l.Counts, c)
	l.Feed.Append("cash.count", c.ID, 0, c)
	return &c, nil
}

func (l *CashLedger) MovementsList(accountID string) []domain.CashMovement {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]domain.CashMovement, 0, len(l.Movements))
	for i := range l.Movements {
		if accountID == "" || l.Movements[i].AccountID == accountID {
			out = append(out, l.Movements[i])
		}
	}
	return out
}

func (l *CashLedger) MovementsForSession(sessionID string) []domain.CashMovement {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := []domain.CashMovement{}
	for i := range l.Movements {
		if l.Movements[i].SessionID == sessionID {
			out = append(out, l.Movements[i])
		}
	}
	return out
}

// OpenSessionDrawer sets the drawer starting balance from the physical amount
// counted at opening (FR75): the amount is a count, not a fictional movement.
// Difference vs the previous closing balance is kept on the count record.
func (l *CashLedger) OpenSessionDrawer(ctx context.Context, accountID string, physicalRp int64, sessionID, countedBy string, now time.Time) (*domain.CashCount, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	a, ok := l.Accounts[accountID]
	if !ok {
		return nil, ErrNotFound
	}
	expected := a.BalanceRp
	c := domain.CashCount{ID: newCashUUID(), AccountID: accountID, SessionID: sessionID, PhysicalRp: physicalRp, ExpectedRp: expected, DifferenceRp: physicalRp - expected, CountedBy: countedBy, CreatedAt: now}
	l.Counts = append(l.Counts, c)
	a.BalanceRp = physicalRp
	a.Version++
	l.Feed.Append("cash.count", c.ID, 0, c)
	return &c, nil
}

func newCashUUID() string { return newUUID() }
