package usecase

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// CashUseCase: T104 needs only the drawer-in movement of a cash payment. T105 adds
// the rest (manual movements, transfers, closing) on this type without changing this signature.
type CashUseCase struct {
	CashRepository *repository.CashRepository
	DB             *gorm.DB // set by Attach; the T104 hook needs none
	Log            *logrus.Logger
	Sessions       *OperationalSessionUseCase
}

func NewCashUseCase(r *repository.CashRepository) *CashUseCase {
	return &CashUseCase{CashRepository: r}
}

// RecordDrawerIn appends a cash payment to the drawer ledger inside the caller's transaction.
// The drawer row is locked first so two cashiers settling at once append in a defined order.
func (c *CashUseCase) RecordDrawerIn(tx *gorm.DB, movementID, sessionID, paymentID string, amountRp int64, actorID, actorRole string, at time.Time) (domain.CashMovement, error) {
	account, err := c.CashRepository.LockAccount(tx, "drawer")
	if err != nil {
		return domain.CashMovement{}, err
	}
	m := domain.CashMovement{
		ID: movementID, AccountID: account.ID, SessionID: sessionID, Direction: "in",
		AmountRp: amountRp, Kind: "payment_cash", RefID: paymentID,
		RecordedBy: actorID, Role: actorRole, OccurredAt: at, CreatedAt: at,
	}
	if err := c.CashRepository.SaveMovement(tx, m); err != nil {
		return domain.CashMovement{}, err
	}
	return m, nil
}

// Attach gives the cash use case a DB and the shift reader for the REST endpoints; T104's
// constructor stays as it was.
func (c *CashUseCase) Attach(db *gorm.DB, log *logrus.Logger, sessions *OperationalSessionUseCase) *CashUseCase {
	c.DB, c.Log, c.Sessions = db, log, sessions
	return c
}

// currentSessionID answers empty when no shift is open: cash recorded outside a shift
// still has to land in the ledger; it simply belongs to no session.
func (c *CashUseCase) currentSessionID(ctx context.Context) string {
	s, err := c.Sessions.Current(ctx)
	if err != nil || s == nil {
		return ""
	}
	return s.ID
}

// CurrentSessionID is read by the recap controller to scope a cashier to the open shift.
func (c *CashUseCase) CurrentSessionID(ctx context.Context) string { return c.currentSessionID(ctx) }

func (c *CashUseCase) fail(err error, detail string) error {
	var p *model.Problem
	if errors.As(err, &p) {
		return p
	}
	if errors.Is(err, model.ErrInsufficientCash) || errors.Is(err, model.ErrInvalidCash) {
		return model.ProblemCashREST(err)
	}
	c.Log.WithError(err).Warn(detail)
	return model.ProblemCashREST(err) // old API: anything else is "account not found"
}

func (c *CashUseCase) Accounts(ctx context.Context) ([]domain.CashAccount, error) {
	out, err := c.CashRepository.Accounts(c.DB.WithContext(ctx))
	if err != nil {
		return nil, c.fail(err, "cash accounts")
	}
	return out, nil
}

func (c *CashUseCase) Movements(ctx context.Context, accountID string, after *model.Cursor, limit int) (rows []domain.CashMovement, next *model.Cursor, err error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err = c.CashRepository.Movements(c.DB.WithContext(ctx), accountID, after, limit+1)
	if err != nil {
		return nil, nil, c.fail(err, "cash movements")
	}
	if len(rows) > limit {
		rows = rows[:limit]
		next = &model.Cursor{At: rows[limit-1].OccurredAt, ID: rows[limit-1].ID}
	}
	return rows, next, nil
}

func (c *CashUseCase) MovementsForSession(ctx context.Context, sessionID string) ([]domain.CashMovement, error) {
	return c.CashRepository.MovementsForSession(c.DB.WithContext(ctx), sessionID)
}

func (c *CashUseCase) RecordManualMovement(ctx context.Context, req model.CashMovementRequest, actor model.Auth, at time.Time) (result domain.CashMovement, err error) {
	if req.MovementID == "" {
		req.MovementID = randomToken()
	}
	sessionID := c.currentSessionID(ctx)
	err = c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) (e error) {
		result, e = c.SaveManualMovement(tx, req, sessionID, actor, at)
		return e
	})
	return result, c.failIf(err, "manual movement")
}

// SaveManualMovement is the in-transaction part, shared with the offline cash.record_movement action.
func (c *CashUseCase) SaveManualMovement(tx *gorm.DB, req model.CashMovementRequest, sessionID string, actor model.Auth, at time.Time) (domain.CashMovement, error) {
	if req.AccountID == "" || req.AmountRp <= 0 || (req.Direction != "in" && req.Direction != "out") {
		return domain.CashMovement{}, model.ErrInvalidCash
	}
	account, err := c.CashRepository.LockAccount(tx, req.AccountID)
	if err != nil {
		return domain.CashMovement{}, err
	}
	if req.Direction == "out" && account.BalanceRp < req.AmountRp {
		return domain.CashMovement{}, model.ErrInsufficientCash
	}
	m := domain.CashMovement{ID: req.MovementID, AccountID: req.AccountID, SessionID: sessionID, Direction: req.Direction,
		AmountRp: req.AmountRp, Kind: "manual_" + req.Direction, Reason: req.Reason, RecordedBy: actor.ID, Role: actor.Role, OccurredAt: at, CreatedAt: at}
	return m, c.CashRepository.SaveMovement(tx, m)
}

func (c *CashUseCase) failIf(err error, detail string) error {
	if err == nil {
		return nil
	}
	return c.fail(err, detail)
}

// RecordTransfer locks both accounts in id order, so two opposite transfers cannot deadlock.
func (c *CashUseCase) RecordTransfer(ctx context.Context, req model.CashTransferRequest, actor model.Auth, at time.Time) (result domain.CashTransfer, err error) {
	if req.TransferID == "" {
		req.TransferID = randomToken()
	}
	sessionID := c.currentSessionID(ctx)
	err = c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if req.SourceID == "" || req.DestID == "" || req.SourceID == req.DestID || req.AmountRp <= 0 {
			return model.ErrInvalidCash
		}
		if existing, err := c.CashRepository.TransferByID(tx, req.TransferID); err != nil {
			return err
		} else if existing != nil {
			result = *existing
			return nil
		}
		ids := []string{req.SourceID, req.DestID}
		sort.Strings(ids)
		accounts := make(map[string]*domain.CashAccount, 2)
		for _, id := range ids {
			a, err := c.CashRepository.LockAccount(tx, id)
			if err != nil {
				return err
			}
			accounts[id] = a
		}
		if accounts[req.SourceID].BalanceRp < req.AmountRp {
			return model.ErrInsufficientCash
		}
		result = domain.CashTransfer{ID: req.TransferID, SourceID: req.SourceID, DestID: req.DestID, AmountRp: req.AmountRp,
			Reason: req.Reason, RecordedBy: actor.ID, Role: actor.Role, CreatedAt: at}
		if err := c.CashRepository.SaveTransfer(tx, result); err != nil {
			return err
		}
		for _, m := range []domain.CashMovement{
			{ID: req.TransferID + "-out", AccountID: req.SourceID, Direction: "out"},
			{ID: req.TransferID + "-in", AccountID: req.DestID, Direction: "in"},
		} {
			m.SessionID, m.AmountRp, m.Kind, m.Reason, m.RefID = sessionID, req.AmountRp, "transfer", req.Reason, req.TransferID
			m.RecordedBy, m.Role, m.OccurredAt, m.CreatedAt = actor.ID, actor.Role, at, at
			if err := c.CashRepository.SaveMovement(tx, m); err != nil {
				return err
			}
		}
		return nil
	})
	return result, c.failIf(err, "transfer")
}

func (c *CashUseCase) RecordCount(ctx context.Context, req model.CashCountRequest, actor model.Auth, at time.Time) (result domain.CashCount, err error) {
	if req.CountID == "" {
		req.CountID = randomToken()
	}
	if req.CountType == "" {
		req.CountType = "spot"
	}
	sessionID := c.currentSessionID(ctx)
	err = c.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if req.AccountID == "" || req.PhysicalRp < 0 {
			return model.ErrInvalidCash
		}
		account, err := c.CashRepository.LockAccount(tx, req.AccountID)
		if err != nil {
			return err
		}
		result = domain.CashCount{ID: req.CountID, AccountID: req.AccountID, SessionID: sessionID, PhysicalRp: req.PhysicalRp,
			ExpectedRp: account.BalanceRp, DifferenceRp: req.PhysicalRp - account.BalanceRp, Reason: req.Reason, CountedBy: actor.ID, CreatedAt: at}
		if result.DifferenceRp != 0 && req.Reason == "" {
			return model.ErrInvalidCash
		}
		return c.CashRepository.SaveCount(tx, result, req.CountType, actor.Role)
	})
	return result, c.failIf(err, "count")
}

func (c *CashUseCase) Recap(ctx context.Context, f model.RecapFilter) (result model.CashRecap, err error) {
	if f.SessionID == "" && (!f.From.Before(f.To) || f.To.Sub(f.From) > model.MaxRecapSpan) {
		return result, model.ProblemCashREST(model.ErrInvalidCash)
	}
	accounts, err := c.CashRepository.Recap(c.DB.WithContext(ctx), f)
	if err != nil {
		return result, c.fail(err, "recap")
	}
	result = model.CashRecap{From: f.From, To: f.To, SessionID: f.SessionID, Accounts: accounts}
	for i := range accounts {
		accounts[i].ExpectedRp = accounts[i].OpeningRp + accounts[i].InRp - accounts[i].OutRp
		result.OpeningRp += accounts[i].OpeningRp
		result.InRp += accounts[i].InRp
		result.OutRp += accounts[i].OutRp
		result.ExpectedRp += accounts[i].ExpectedRp
		result.DifferenceRp += accounts[i].DifferenceRp
	}
	return result, nil
}

// CreateAccount runs inside the action transaction (cash.create_account).
func (c *CashUseCase) CreateAccount(tx *gorm.DB, req model.CreateAccountRequest, actor model.Auth, at time.Time) (domain.CashAccount, error) {
	if req.AccountID == "" || req.Name == "" || len(req.Name) > 100 || req.OpeningRp < 0 ||
		(req.Kind != "bank" && req.Kind != "wallet" && req.Kind != "cafe") {
		return domain.CashAccount{}, model.ErrInvalidCash
	}
	if err := c.CashRepository.CreateAccount(tx, domain.CashAccount{ID: req.AccountID, Name: req.Name, Kind: req.Kind, Version: 1}); err != nil {
		return domain.CashAccount{}, err
	}
	if req.OpeningRp > 0 {
		if err := c.CashRepository.SaveMovement(tx, domain.CashMovement{ID: req.AccountID + "-opening", AccountID: req.AccountID, Direction: "in",
			AmountRp: req.OpeningRp, Kind: "opening", Reason: "saldo awal", RecordedBy: actor.ID, Role: actor.Role, OccurredAt: at, CreatedAt: at}); err != nil {
			return domain.CashAccount{}, err
		}
	}
	return domain.CashAccount{ID: req.AccountID, Name: req.Name, Kind: req.Kind, BalanceRp: req.OpeningRp, Version: 1}, nil
}
