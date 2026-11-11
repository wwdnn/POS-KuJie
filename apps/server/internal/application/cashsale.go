package application

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrDrawerShort          = errors.New("cash tendered is below amount due")
	ErrDuplicateCashSale    = errors.New("cash sale already recorded")
	ErrCashOnTableOrder     = errors.New("table orders are qris only")
	ErrStaleCashPolicy      = errors.New("cash policy revision moved")
	ErrCapabilityOff        = errors.New("capability is switched off")
	ErrInvalidCustomerLabel = errors.New("customer label must be 1 to 60 characters")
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
	CompleteIfDelivered(ctx context.Context, orderID string, at time.Time) (bool, error)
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
	CustomerLabel   string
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
			Status: domain.OrderAwaitingPayment, Payment: domain.PaymentUnpaid, Source: "counter", Version: 1, CustomerLabel: command.CustomerLabel,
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
		total, err := s.priceItems(ctx, &order, command.Items)
		if err != nil {
			return err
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
		topUp := (order.Status == domain.OrderQueued || order.Status == domain.OrderReservePaid) && order.Payment == domain.PaymentPartial // selisih koreksi (FR52)
		if order.Status != domain.OrderAwaitingPayment && order.Status != domain.OrderAwaitingVerification && !topUp {
			return ErrInvalidOrder
		}
		// Cash belongs at the counter; table orders stay QRIS-only so the
		// drawer never holds money nobody watched being handed over.
		if order.Source == "table" {
			return ErrCashOnTableOrder
		}
		now := command.At.UTC()
		// Sisa tagihan sebelum uang ini masuk; tunai yang dibundarkan punya total sendiri.
		amountDue := order.RemainingDueRp
		if order.CashRounding != nil {
			amountDue = order.CashRounding.AfterRp - order.PaidRp
		}
		payment := domain.Payment{
			ID: command.PaymentID, OrderID: order.ID, Method: "cash", AmountRp: command.CashTenderedRp,
			CashTenderedRp: command.CashTenderedRp, ReceivedAt: now, VerifiedByID: command.ActorID, VerifiedAt: now,
		}
		settled := int64(0)
		switch {
		case amountDue > 0 && command.CashTenderedRp >= amountDue:
			order.PaidRp += amountDue
			payment.AmountRp = amountDue
			payment.CashChangeRp = command.CashTenderedRp - amountDue
			settled = amountDue
			order.Payment = domain.PaymentVerified
			order.RemainingDueRp = 0
			order.AccessUntil = now.Add(AccessDuration)
			if !topUp {
				order.Status = domain.OrderQueued
				if order.QueueNumber, err = s.repository.NextQueueNumber(ctx, order.OperationalSessionID); err != nil {
					return err
				}
			}
		case amountDue <= 0:
			return ErrInvalidOrder
		default:
			order.PaidRp += command.CashTenderedRp
			order.Payment = domain.PaymentPartial
			order.RemainingDueRp = amountDue - command.CashTenderedRp
			settled = command.CashTenderedRp
		}
		order.Version++
		if err := s.repository.SavePayment(ctx, payment); err != nil {
			return err
		}
		if err := s.repository.SaveOrder(ctx, *order); err != nil {
			return err
		}
		if order.Status == domain.OrderQueued && !topUp {
			if err := s.saveWork(ctx, *order); err != nil {
				return err
			}
		}
		if topUp && order.Payment == domain.PaymentVerified {
			if done, err := s.repository.CompleteIfDelivered(ctx, order.ID, now); err != nil {
				return err
			} else if done {
				order.Status, order.Version = domain.OrderCompleted, order.Version+1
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

// priceItems snapshots every requested item from the live catalog onto the
// order and returns the total including the takeaway fee already on it.
func (s *CashSaleService) priceItems(ctx context.Context, order *domain.Order, requested []CashSaleItem) (int64, error) {
	total := order.TakeawayFeeRp
	for _, want := range requested {
		menu, err := s.repository.Menu(ctx, want.MenuID)
		if err != nil {
			return 0, err
		}
		if menu == nil || !menu.Active || !menu.Available {
			return 0, ErrMenuUnavailable
		}
		if want.ItemID == "" || want.Quantity <= 0 || len(want.Notes) > 500 {
			return 0, ErrInvalidOrder
		}
		item := domain.OrderItem{
			ItemID: want.ItemID, MenuID: menu.ID, Name: menu.Name, WorkGroupID: menu.WorkGroupID,
			Quantity: want.Quantity, Notes: want.Notes, UnitPriceRp: menu.PriceRp, Options: []domain.OrderOption{},
		}
		for _, optionID := range want.OptionIDs {
			option, err := s.repository.Option(ctx, menu.ID, optionID)
			if err != nil || option == nil {
				return 0, ErrMenuUnavailable
			}
			item.Options = append(item.Options, *option)
			item.UnitPriceRp += option.PriceRp
		}
		item.LineTotalRp = item.UnitPriceRp * int64(item.Quantity)
		total += item.LineTotalRp
		order.Items = append(order.Items, item)
	}
	return total, nil
}

type QRISSaleCommand struct {
	OrderID         string
	ServiceType     domain.ServiceType
	CustomerLabel   string
	Items           []CashSaleItem
	AcceptedTotalRp int64
	Now             time.Time
}

// CheckoutWindow is how long a QRIS code stays payable.
const CheckoutWindow = 15 * time.Minute

// CreateQRISSale opens a counter order that waits for a QRIS payment. It
// takes no table and no queue number: the order only joins the queue once a
// cashier verifies the money (PaymentService.VerifyQRIS). Repeating an order
// id returns the stored order, so a lost reply is safe to retry.
func (s *CashSaleService) CreateQRISSale(ctx context.Context, command QRISSaleCommand) (result domain.Order, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if command.OrderID == "" || len(command.Items) == 0 {
			return ErrInvalidOrder
		}
		if existing, err := s.repository.ExistingOrderByID(ctx, command.OrderID); err != nil {
			return err
		} else if existing != nil {
			stored, err := s.repository.LockOrder(ctx, command.OrderID)
			if err != nil {
				return err
			}
			result = *stored
			return nil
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
		order := domain.Order{
			ID: command.OrderID, OperationalSessionID: session.ID, ServiceType: command.ServiceType,
			Status: domain.OrderAwaitingPayment, Payment: domain.PaymentUnpaid, Source: "counter", Version: 1, CustomerLabel: command.CustomerLabel,
		}
		if command.ServiceType == domain.Takeaway {
			order.TakeawayFeeRp = settings.TakeawayFeeRp
		}
		total, err := s.priceItems(ctx, &order, command.Items)
		if err != nil {
			return err
		}
		if command.AcceptedTotalRp != total {
			return ErrRepriceRequired
		}
		now := command.Now.UTC()
		order.TotalRp, order.RemainingDueRp = total, total
		order.Checkout = domain.Checkout{Activated: true, StartedAt: now, DeadlineAt: now.Add(CheckoutWindow)}
		order.AccessUntil = now.Add(AccessDuration)
		if order.Code, err = s.repository.NextOrderCode(ctx); err != nil {
			return err
		}
		if err := s.repository.SaveCounterOrder(ctx, order); err != nil {
			return err
		}
		result = order
		return nil
	})
	return result, err
}

// CustomerLabel trims and checks the FR122 identity of a counter order.
// A missing field (nil) is an offline order queued before the field existed:
// it passes as ” only when allowMissing. A present field must be 1 to 60 characters.
func CustomerLabel(raw *string, allowMissing bool) (string, error) {
	if raw == nil {
		if allowMissing {
			return "", nil
		}
		return "", ErrInvalidCustomerLabel
	}
	label := strings.TrimSpace(*raw) // also strips NBSP U+00A0
	if n := utf8.RuneCountInString(label); n == 0 || n > 60 || strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return "", ErrInvalidCustomerLabel
	}
	return label, nil
}
