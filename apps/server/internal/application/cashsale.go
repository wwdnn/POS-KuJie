package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrDrawerShort       = errors.New("cash tendered is below amount due")
	ErrDuplicateCashSale = errors.New("cash sale already recorded")
	ErrCashOnTableOrder  = errors.New("table orders are qris only")
	ErrStaleCashPolicy   = errors.New("cash policy revision moved")
)

// AccessDuration is how long a customer may still open a paid order's status
// page after payment.
const AccessDuration = 5 * time.Hour

type CashSaleRepository interface {
	LockOpenSession(context.Context) (domain.OperationalSession, error)
	LockSettings(context.Context) (domain.RoundingSettings, error)
	ExistingOrderByID(context.Context, string) (*domain.Order, error)
	Table(context.Context, string) (*domain.Table, error)
	Menu(context.Context, string) (*domain.MenuItem, error)
	Option(context.Context, string, string) (*domain.OrderOption, error)
	NextOrderCode(context.Context) (string, error)
	NextQueueNumber(context.Context, string) (int64, error)
	SaveCounterOrder(context.Context, domain.Order) error
	SaveOrder(context.Context, domain.Order) error
	SavePayment(context.Context, domain.Payment) error
	SaveWorkRequirements(context.Context, []domain.WorkRequirement) error
	LockAccount(context.Context, string) (*domain.CashAccount, error)
	SaveMovement(context.Context, domain.CashMovement) error
	LockOrder(context.Context, string) (*domain.Order, error)
}

type CashSaleItem struct {
	ItemID    string
	MenuID    string
	Quantity  int
	Notes     string
	OptionIDs []string
}

type CashSaleCommand struct {
	OrderID         string
	PaymentID       string
	MovementID      string
	TableID         string
	ServiceType     domain.ServiceType
	Items           []CashSaleItem
	AcceptedTotalRp int64
	CashTenderedRp  int64
	PolicyRevision  int64
	ActorID         string
	ActorRole       string
	At              time.Time
}

type CashPaymentCommand struct {
	OrderID        string
	PaymentID      string
	MovementID     string
	CashTenderedRp int64
	ActorID        string
	ActorRole      string
	At             time.Time
}

type CashSaleResult struct {
	Order    domain.Order
	Payment  domain.Payment
	Movement domain.CashMovement
}

type CashSaleService struct {
	transactions TransactionRunner
	repository   CashSaleRepository
}

func NewCashSaleService(transactions TransactionRunner, repository CashSaleRepository) *CashSaleService {
	return &CashSaleService{transactions: transactions, repository: repository}
}

// RecordSale creates a counter order and settles it with cash in one commit:
// order, payment, drawer movement, and queue number land together or not at
// all, so a crash mid-sale can never leave money counted without an order.
func (s *CashSaleService) RecordSale(ctx context.Context, command CashSaleCommand) (result CashSaleResult, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if command.OrderID == "" || command.PaymentID == "" || command.MovementID == "" || len(command.Items) == 0 || command.CashTenderedRp < 0 {
			return ErrInvalidOrder
		}
		if existing, err := s.repository.ExistingOrderByID(ctx, command.OrderID); err != nil {
			return err
		} else if existing != nil {
			return ErrDuplicateCashSale
		}
		session, err := s.repository.LockOpenSession(ctx)
		if err != nil {
			return err
		}
		if session.Status != domain.ActiveAccepting {
			return ErrOrderingClosed
		}
		settings, err := s.repository.LockSettings(ctx)
		if err != nil {
			return err
		}
		if command.PolicyRevision != 0 && command.PolicyRevision != settings.Revision {
			return ErrStaleCashPolicy
		}
		order := domain.Order{
			ID: command.OrderID, OperationalSessionID: session.ID, ServiceType: command.ServiceType,
			Status: domain.OrderAwaitingPayment, Payment: domain.PaymentUnpaid, Source: "counter", Version: 1,
		}
		if command.TableID != "" {
			table, err := s.repository.Table(ctx, command.TableID)
			if err != nil {
				return err
			}
			if table == nil || !table.Active {
				return ErrInvalidOrder
			}
			order.Table = table
		}
		if command.ServiceType == domain.Takeaway {
			order.TakeawayFeeRp = settings.TakeawayFeeRp
		}
		total := order.TakeawayFeeRp
		for _, requested := range command.Items {
			menu, err := s.repository.Menu(ctx, requested.MenuID)
			if err != nil {
				return err
			}
			if menu == nil || !menu.Active || !menu.Available {
				return ErrMenuUnavailable
			}
			if requested.ItemID == "" || requested.Quantity <= 0 || len(requested.Notes) > 500 {
				return ErrInvalidOrder
			}
			item := domain.OrderItem{
				ItemID: requested.ItemID, MenuID: menu.ID, Name: menu.Name, WorkGroupID: menu.WorkGroupID,
				Quantity: requested.Quantity, Notes: requested.Notes, UnitPriceRp: menu.PriceRp, Options: []domain.OrderOption{},
			}
			for _, optionID := range requested.OptionIDs {
				option, err := s.repository.Option(ctx, menu.ID, optionID)
				if err != nil || option == nil {
					return ErrMenuUnavailable
				}
				item.Options = append(item.Options, *option)
				item.UnitPriceRp += option.PriceRp
			}
			item.LineTotalRp = item.UnitPriceRp * int64(item.Quantity)
			total += item.LineTotalRp
			order.Items = append(order.Items, item)
		}
		if command.AcceptedTotalRp != total {
			return ErrRepriceRequired
		}
		delta, after := domain.RoundCash(total, settings.Mode, settings.MultipleRp)
		if command.CashTenderedRp < after {
			return ErrDrawerShort
		}
		now := command.At.UTC()
		order.TotalRp = after
		order.PaidRp = after
		order.RemainingDueRp = 0
		order.CashRounding = &domain.RoundInfo{Mode: settings.Mode, MultipleRp: settings.MultipleRp, BeforeRp: total, DeltaRp: delta, AfterRp: after, Revision: settings.Revision}
		order.Status = domain.OrderQueued
		order.Payment = domain.PaymentVerified
		order.AccessUntil = now.Add(AccessDuration)
		if order.Code, err = s.repository.NextOrderCode(ctx); err != nil {
			return err
		}
		if order.QueueNumber, err = s.repository.NextQueueNumber(ctx, session.ID); err != nil {
			return err
		}
		if err := s.repository.SaveCounterOrder(ctx, order); err != nil {
			return err
		}
		payment := domain.Payment{
			ID: command.PaymentID, OrderID: order.ID, Method: "cash", AmountRp: after,
			CashTenderedRp: command.CashTenderedRp, CashChangeRp: command.CashTenderedRp - after,
			ReceivedAt: now, VerifiedByID: command.ActorID, VerifiedAt: now,
		}
		if err := s.repository.SavePayment(ctx, payment); err != nil {
			return err
		}
		if err := s.saveWork(ctx, order); err != nil {
			return err
		}
		movement, err := s.recordDrawerIn(ctx, command.MovementID, session.ID, payment.ID, after, command.ActorID, command.ActorRole, now)
		if err != nil {
			return err
		}
		result = CashSaleResult{Order: order, Payment: payment, Movement: movement}
		return nil
	})
	return result, err
}

// RecordPayment settles an existing counter order with cash, fully or partly.
func (s *CashSaleService) RecordPayment(ctx context.Context, command CashPaymentCommand) (result CashSaleResult, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if command.CashTenderedRp <= 0 || command.PaymentID == "" || command.MovementID == "" {
			return ErrInvalidOrder
		}
		order, err := s.repository.LockOrder(ctx, command.OrderID)
		if err != nil {
			return err
		}
		if order.Status != domain.OrderAwaitingPayment && order.Status != domain.OrderAwaitingVerification {
			return ErrInvalidOrder
		}
		// Cash belongs at the counter; table orders stay QRIS-only so the
		// drawer never holds money nobody watched being handed over.
		if order.Source == "table" {
			return ErrCashOnTableOrder
		}
		now := command.At.UTC()
		amountDue := order.RemainingDueRp
		if order.CashRounding != nil {
			amountDue = order.CashRounding.AfterRp - order.PaidRp
		}
		payment := domain.Payment{
			ID: command.PaymentID, OrderID: order.ID, Method: "cash", AmountRp: command.CashTenderedRp,
			CashTenderedRp: command.CashTenderedRp, ReceivedAt: now, VerifiedByID: command.ActorID, VerifiedAt: now,
		}
		order.PaidRp += command.CashTenderedRp
		settled := int64(0)
		switch {
		case amountDue > 0 && order.PaidRp >= amountDue:
			payment.AmountRp = amountDue
			payment.CashChangeRp = command.CashTenderedRp - amountDue
			settled = amountDue
			order.Payment = domain.PaymentVerified
			order.RemainingDueRp = 0
			order.Status = domain.OrderQueued
			order.AccessUntil = now.Add(AccessDuration)
			if order.QueueNumber, err = s.repository.NextQueueNumber(ctx, order.OperationalSessionID); err != nil {
				return err
			}
		case amountDue <= 0:
			return ErrInvalidOrder
		default:
			order.Payment = domain.PaymentPartial
			order.RemainingDueRp = amountDue - order.PaidRp
			settled = command.CashTenderedRp
		}
		order.Version++
		if err := s.repository.SavePayment(ctx, payment); err != nil {
			return err
		}
		if err := s.repository.SaveOrder(ctx, *order); err != nil {
			return err
		}
		if order.Status == domain.OrderQueued {
			if err := s.saveWork(ctx, *order); err != nil {
				return err
			}
		}
		movement, err := s.recordDrawerIn(ctx, command.MovementID, order.OperationalSessionID, payment.ID, settled, command.ActorID, command.ActorRole, now)
		if err != nil {
			return err
		}
		result = CashSaleResult{Order: *order, Payment: payment, Movement: movement}
		return nil
	})
	return result, err
}

func (s *CashSaleService) saveWork(ctx context.Context, order domain.Order) error {
	quantities := map[string]int64{}
	for _, item := range order.Items {
		quantities[item.WorkGroupID] += int64(item.Quantity)
	}
	requirements := make([]domain.WorkRequirement, 0, len(quantities))
	for groupID, quantity := range quantities {
		requirements = append(requirements, domain.WorkRequirement{
			ID: order.ID + "/" + groupID, OrderID: order.ID, GroupID: groupID,
			Status: "pending", RequiredQuantity: quantity, Version: 1,
		})
	}
	return s.repository.SaveWorkRequirements(ctx, requirements)
}

func (s *CashSaleService) recordDrawerIn(ctx context.Context, movementID, sessionID, paymentID string, amountRp int64, actorID, actorRole string, at time.Time) (domain.CashMovement, error) {
	// Lock the drawer row first so two cashiers settling at the same moment
	// append their movements in a defined order instead of racing.
	account, err := s.repository.LockAccount(ctx, "drawer")
	if err != nil {
		return domain.CashMovement{}, err
	}
	movement := domain.CashMovement{
		ID: movementID, AccountID: account.ID, SessionID: sessionID, Direction: "in",
		AmountRp: amountRp, Kind: "payment_cash", RefID: paymentID,
		RecordedBy: actorID, Role: actorRole, OccurredAt: at, CreatedAt: at,
	}
	if err := s.repository.SaveMovement(ctx, movement); err != nil {
		return domain.CashMovement{}, err
	}
	return movement, nil
}
