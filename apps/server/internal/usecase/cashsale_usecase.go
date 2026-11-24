package usecase

import (
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// checkoutWindow is how long a POS QRIS code stays payable.
const checkoutWindow = 15 * time.Minute

// CashSaleUseCase writes counter sales. Methods take the action transaction (tx) so the
// order, payment, drawer movement and queue number commit together or not at all.
type CashSaleUseCase struct {
	Orders   *repository.OrderRepository
	Payments *repository.PaymentRepository
	Sales    *repository.CashSaleRepository
	Settings *repository.SettingsRepository
	Cash     *CashUseCase
}

func NewCashSaleUseCase(o *repository.OrderRepository, p *repository.PaymentRepository, s *repository.CashSaleRepository,
	st *repository.SettingsRepository, cash *CashUseCase) *CashSaleUseCase {
	return &CashSaleUseCase{Orders: o, Payments: p, Sales: s, Settings: st, Cash: cash}
}

type CashSaleItem struct {
	ItemID, MenuID, Notes string
	Quantity              int
	OptionIDs             []string
}

type CashSaleCommand struct {
	OrderID, PaymentID, MovementID, TableID string
	ServiceType                             domain.ServiceType
	CustomerLabel                           string
	Items                                   []CashSaleItem
	AcceptedTotalRp, CashTenderedRp         int64
	PolicyRevision                          int64
	ActorID, ActorRole                      string
	At                                      time.Time
}

type CashPaymentCommand struct {
	OrderID, PaymentID, MovementID string
	CashTenderedRp                 int64
	ActorID, ActorRole             string
	At                             time.Time
}

type CashSaleResult struct {
	Order    domain.Order        `json:"order"`
	Payment  domain.Payment      `json:"payment"`
	Movement domain.CashMovement `json:"movement"`
}

// openSession locks the accepting shift; ErrOrderingClosed when none.
func (c *CashSaleUseCase) openSession(tx *gorm.DB) (*entity.OperationalSession, error) {
	s, err := c.Orders.LockOpenSession(tx)
	if err != nil {
		return nil, err
	}
	if s == nil || s.Status != string(domain.ActiveAccepting) {
		return nil, model.ErrOrderingClosed
	}
	return s, nil
}

// RecordSale creates a counter order and settles it with cash in one commit.
func (c *CashSaleUseCase) RecordSale(tx *gorm.DB, cmd CashSaleCommand) (CashSaleResult, error) {
	if cmd.OrderID == "" || cmd.PaymentID == "" || cmd.MovementID == "" || len(cmd.Items) == 0 || cmd.CashTenderedRp < 0 {
		return CashSaleResult{}, model.ErrInvalidOrder
	}
	if exists, err := c.Sales.ExistingOrderByID(tx, cmd.OrderID); err != nil {
		return CashSaleResult{}, err
	} else if exists {
		return CashSaleResult{}, model.ErrDuplicateCashSale
	}
	session, err := c.openSession(tx)
	if err != nil {
		return CashSaleResult{}, err
	}
	settings, err := c.Settings.Lock(tx)
	if err != nil {
		return CashSaleResult{}, err
	}
	if cmd.PolicyRevision != 0 && cmd.PolicyRevision != settings.Revision {
		return CashSaleResult{}, model.ErrStaleCashPolicy
	}
	order := domain.Order{ID: cmd.OrderID, OperationalSessionID: session.ID, ServiceType: cmd.ServiceType,
		Status: domain.OrderAwaitingPayment, Payment: domain.PaymentUnpaid, Source: "counter", Version: 1, CustomerLabel: cmd.CustomerLabel}
	if cmd.TableID != "" {
		table, err := c.Sales.Table(tx, cmd.TableID)
		if err != nil {
			return CashSaleResult{}, err
		}
		if table == nil || !table.Active {
			return CashSaleResult{}, model.ErrInvalidOrder
		}
		order.Table = table
	}
	if cmd.ServiceType == domain.Takeaway {
		order.TakeawayFeeRp = settings.TakeawayFeeRp
	}
	total, err := c.priceItems(tx, &order, cmd.Items)
	if err != nil {
		return CashSaleResult{}, err
	}
	if cmd.AcceptedTotalRp != total {
		return CashSaleResult{}, model.ErrRepriceRequired
	}
	delta, after := domain.RoundCash(total, settings.Mode, settings.MultipleRp)
	if cmd.CashTenderedRp < after {
		return CashSaleResult{}, model.ErrDrawerShort
	}
	now := cmd.At.UTC()
	order.TotalRp, order.PaidRp, order.RemainingDueRp = after, after, 0
	order.CashRounding = &domain.RoundInfo{Mode: settings.Mode, MultipleRp: settings.MultipleRp, BeforeRp: total, DeltaRp: delta, AfterRp: after, Revision: settings.Revision}
	order.Status, order.Payment, order.AccessUntil = domain.OrderQueued, domain.PaymentVerified, now.Add(accessDuration)
	if order.Code, err = c.Orders.NextCode(tx); err != nil {
		return CashSaleResult{}, err
	}
	if order.QueueNumber, err = c.Payments.NextQueueNumber(tx, session.ID); err != nil {
		return CashSaleResult{}, err
	}
	if err := c.Sales.SaveCounterOrder(tx, order); err != nil {
		return CashSaleResult{}, err
	}
	if err := c.Orders.Publish(tx, order.ID); err != nil {
		return CashSaleResult{}, err
	}
	payment := domain.Payment{ID: cmd.PaymentID, OrderID: order.ID, Method: "cash", AmountRp: after,
		CashTenderedRp: cmd.CashTenderedRp, CashChangeRp: cmd.CashTenderedRp - after,
		ReceivedAt: now, VerifiedByID: cmd.ActorID, VerifiedAt: now}
	if err := c.Payments.SavePayment(tx, payment); err != nil {
		return CashSaleResult{}, err
	}
	if err := c.Payments.SaveWorkRequirements(tx, workRequirements(order)); err != nil {
		return CashSaleResult{}, err
	}
	m, err := c.Cash.RecordDrawerIn(tx, cmd.MovementID, session.ID, payment.ID, after, cmd.ActorID, cmd.ActorRole, now)
	if err != nil {
		return CashSaleResult{}, err
	}
	return CashSaleResult{Order: order, Payment: payment, Movement: m}, nil
}

// RecordPayment settles an existing counter order with cash, fully or partly.
func (c *CashSaleUseCase) RecordPayment(tx *gorm.DB, cmd CashPaymentCommand) (CashSaleResult, error) {
	if cmd.CashTenderedRp <= 0 || cmd.PaymentID == "" || cmd.MovementID == "" {
		return CashSaleResult{}, model.ErrInvalidOrder
	}
	order, err := c.Payments.LockOrder(tx, cmd.OrderID)
	if err != nil {
		return CashSaleResult{}, err
	}
	topUp := (order.Status == domain.OrderQueued || order.Status == domain.OrderReservePaid) && order.Payment == domain.PaymentPartial // selisih koreksi (FR52)
	if order.Status != domain.OrderAwaitingPayment && order.Status != domain.OrderAwaitingVerification && !topUp {
		return CashSaleResult{}, model.ErrInvalidOrder
	}
	// Cash belongs at the counter; table orders stay QRIS-only.
	if order.Source == "table" {
		return CashSaleResult{}, model.ErrCashOnTableOrder
	}
	now := cmd.At.UTC()
	amountDue := order.RemainingDueRp
	if order.CashRounding != nil {
		amountDue = order.CashRounding.AfterRp - order.PaidRp
	}
	payment := domain.Payment{ID: cmd.PaymentID, OrderID: order.ID, Method: "cash", AmountRp: cmd.CashTenderedRp,
		CashTenderedRp: cmd.CashTenderedRp, ReceivedAt: now, VerifiedByID: cmd.ActorID, VerifiedAt: now}
	var settled int64
	switch {
	case amountDue > 0 && cmd.CashTenderedRp >= amountDue:
		order.PaidRp += amountDue
		payment.AmountRp, payment.CashChangeRp, settled = amountDue, cmd.CashTenderedRp-amountDue, amountDue
		order.Payment, order.RemainingDueRp, order.AccessUntil = domain.PaymentVerified, 0, now.Add(accessDuration)
		if !topUp {
			order.Status = domain.OrderQueued
			if order.QueueNumber, err = c.Payments.NextQueueNumber(tx, order.OperationalSessionID); err != nil {
				return CashSaleResult{}, err
			}
		}
	case amountDue <= 0:
		return CashSaleResult{}, model.ErrInvalidOrder
	default:
		order.PaidRp += cmd.CashTenderedRp
		order.Payment = domain.PaymentPartial
		order.RemainingDueRp = amountDue - cmd.CashTenderedRp
		settled = cmd.CashTenderedRp
	}
	order.Version++
	if err := c.Payments.SavePayment(tx, payment); err != nil {
		return CashSaleResult{}, err
	}
	if err := c.Payments.SaveOrder(tx, *order); err != nil {
		return CashSaleResult{}, err
	}
	if order.Status == domain.OrderQueued && !topUp {
		if err := c.Payments.SaveWorkRequirements(tx, workRequirements(*order)); err != nil {
			return CashSaleResult{}, err
		}
	}
	if topUp && order.Payment == domain.PaymentVerified {
		done, err := c.Payments.CompleteIfDelivered(tx, order.ID, now, now.Add(accessDuration))
		if err != nil {
			return CashSaleResult{}, err
		}
		if done {
			order.Status, order.Version = domain.OrderCompleted, order.Version+1
		}
	}
	m, err := c.Cash.RecordDrawerIn(tx, cmd.MovementID, order.OperationalSessionID, payment.ID, settled, cmd.ActorID, cmd.ActorRole, now)
	if err != nil {
		return CashSaleResult{}, err
	}
	return CashSaleResult{Order: *order, Payment: payment, Movement: m}, nil
}

type QRISSaleCommand struct {
	OrderID         string
	ServiceType     domain.ServiceType
	CustomerLabel   string
	Items           []CashSaleItem
	AcceptedTotalRp int64
	Now             time.Time
}

// CreateQRISSale opens a counter order that waits for a QRIS payment: no table, no queue
// number until a cashier verifies the money. Repeating an order id returns the stored order.
func (c *CashSaleUseCase) CreateQRISSale(tx *gorm.DB, cmd QRISSaleCommand) (*domain.Order, error) {
	if cmd.OrderID == "" || len(cmd.Items) == 0 {
		return nil, model.ErrInvalidOrder
	}
	if exists, err := c.Sales.ExistingOrderByID(tx, cmd.OrderID); err != nil {
		return nil, err
	} else if exists {
		return c.Payments.LockOrder(tx, cmd.OrderID)
	}
	session, err := c.openSession(tx)
	if err != nil {
		return nil, err
	}
	settings, err := c.Settings.Lock(tx)
	if err != nil {
		return nil, err
	}
	order := domain.Order{ID: cmd.OrderID, OperationalSessionID: session.ID, ServiceType: cmd.ServiceType,
		Status: domain.OrderAwaitingPayment, Payment: domain.PaymentUnpaid, Source: "counter", Version: 1, CustomerLabel: cmd.CustomerLabel}
	if cmd.ServiceType == domain.Takeaway {
		order.TakeawayFeeRp = settings.TakeawayFeeRp
	}
	total, err := c.priceItems(tx, &order, cmd.Items)
	if err != nil {
		return nil, err
	}
	if cmd.AcceptedTotalRp != total {
		return nil, model.ErrRepriceRequired
	}
	now := cmd.Now.UTC()
	order.TotalRp, order.RemainingDueRp = total, total
	order.Checkout = domain.Checkout{Activated: true, StartedAt: now, DeadlineAt: now.Add(checkoutWindow)}
	order.AccessUntil = now.Add(accessDuration)
	if order.Code, err = c.Orders.NextCode(tx); err != nil {
		return nil, err
	}
	if err := c.Sales.SaveCounterOrder(tx, order); err != nil {
		return nil, err
	}
	if err := c.Orders.Publish(tx, order.ID); err != nil {
		return nil, err
	}
	return &order, nil
}

// priceItems snapshots every requested item from the live catalog onto the order and
// returns the total including the takeaway fee already on it.
func (c *CashSaleUseCase) priceItems(tx *gorm.DB, order *domain.Order, requested []CashSaleItem) (int64, error) {
	total := order.TakeawayFeeRp
	for _, want := range requested {
		menu, err := c.Orders.Menu(tx, want.MenuID)
		if err != nil {
			return 0, err
		}
		if menu == nil || !menu.Active || !menu.Available {
			return 0, model.ErrMenuUnavailable
		}
		if want.ItemID == "" || want.Quantity <= 0 || len(want.Notes) > 500 {
			return 0, model.ErrInvalidOrder
		}
		item := domain.OrderItem{ItemID: want.ItemID, MenuID: menu.ID, Name: menu.Name, WorkGroupID: menu.WorkGroupID,
			Quantity: want.Quantity, Notes: want.Notes, UnitPriceRp: menu.PriceRp, Options: []domain.OrderOption{}}
		for _, optionID := range want.OptionIDs {
			o, err := c.Orders.Option(tx, menu.ID, optionID)
			if err != nil || o == nil {
				return 0, model.ErrMenuUnavailable
			}
			item.Options = append(item.Options, domain.OrderOption{GroupID: o.GroupID, GroupName: o.GroupName, OptionID: o.OptionID, Name: o.Name, PriceRp: o.PriceDeltaRp})
			item.UnitPriceRp += o.PriceDeltaRp
		}
		item.LineTotalRp = item.UnitPriceRp * int64(item.Quantity)
		total += item.LineTotalRp
		order.Items = append(order.Items, item)
	}
	return total, nil
}
