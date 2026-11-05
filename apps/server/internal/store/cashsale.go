package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var ErrDrawerShort = errors.New("cash drawer cannot make change")

// CounterCashSale creates a counter order and settles it with cash in one
// atomic step (FR17, FR102): order + payment + drawer movement + queue number
// commit together, or nothing does.
type CounterCashSale struct {
	ActionID         string
	Actor            domain.StaffUser
	Session          domain.OperationalSession
	Catalog          CatalogSnapshot
	Ledger           *CashLedger
	OrderID          string
	TableID          string
	ServiceType      domain.ServiceType
	Items            []NewOrderItem
	AcceptedTotalRp  int64 // pre-rounding total as computed by the cashier device
	CashTenderedRp   int64
	PolicyRevision   int64
}

type CashSaleResult struct {
	Order   *domain.Order    `json:"order"`
	Payment domain.Payment   `json:"payment"`
	Movement domain.CashMovement `json:"cash_movement"`
}

func (c *CustomerStore) RecordCashSale(ctx context.Context, req CounterCashSale) (*CashSaleResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.OrderID == "" || req.CashTenderedRp < 0 || len(req.Items) == 0 {
		return nil, ErrInvalid
	}
	if req.Session.Status != domain.ActiveAccepting {
		return nil, &OrderingClosedError{Reason: string(req.Session.Status)}
	}
	settings := req.Ledger.SettingsSnapshot()
	if req.PolicyRevision != 0 && req.PolicyRevision != settings.Revision {
		return nil, ErrConflict
	}
	// Build the order outside the lock, same pricing rules as table orders.
	o := &domain.Order{
		ID:                   req.OrderID,
		OperationalSessionID: req.Session.ID,
		ServiceType:          req.ServiceType,
		Status:               domain.OrderAwaitingPayment,
		Payment:              domain.PaymentUnpaid,
		Source:               "counter",
		Version:              1,
	}
	if req.TableID != "" {
		t := req.Catalog.Table(req.TableID)
		if t == nil || !t.Active {
			return nil, ErrNotFound
		}
		o.Table = t
	}
	fee := settings.TakeawayFeeRp
	if req.ServiceType == domain.Takeaway {
		o.TakeawayFeeRp = fee
	}
	total := o.TakeawayFeeRp
	for _, li := range req.Items {
		menu := req.Catalog.Menu(li.MenuID)
		if menu == nil || !menu.Active || !menu.Available {
			return nil, ErrNotFound
		}
		if li.Quantity <= 0 || len(li.Notes) > 500 {
			return nil, ErrInvalid
		}
		item := domain.OrderItem{
			ItemID:      li.ItemID,
			MenuID:      menu.ID,
			Name:        menu.Name,
			WorkGroupID: menu.WorkGroupID,
			Quantity:    li.Quantity,
			Notes:       li.Notes,
			UnitPriceRp: menu.PriceRp,
		}
		for _, og := range li.OptionIDs {
			opt := req.Catalog.Option(menu, og)
			if opt == nil {
				return nil, ErrNotFound
			}
			item.Options = append(item.Options, *opt)
			item.UnitPriceRp += opt.PriceRp
		}
		item.LineTotalRp = item.UnitPriceRp * int64(item.Quantity)
		total += item.LineTotalRp
		o.Items = append(o.Items, item)
	}
	if len(o.Items) == 0 {
		return nil, ErrInvalid
	}
	if req.AcceptedTotalRp != total {
		return nil, &RepriceError{Order: o, Accepted: req.AcceptedTotalRp}
	}
	delta, after := domain.RoundCash(total, settings.Mode, settings.MultipleRp)
	if req.CashTenderedRp < after {
		return nil, ErrDrawerShort
	}
	o.TotalRp = after
	o.CashRounding = &domain.RoundInfo{
		Mode: settings.Mode, MultipleRp: settings.MultipleRp,
		BeforeRp: total, DeltaRp: delta, AfterRp: after, Revision: settings.Revision,
	}
	o.RemainingDueRp = 0
	pay := domain.Payment{
		ID: newUUID(), OrderID: o.ID, Method: "cash", AmountRp: after,
		CashTenderedRp: req.CashTenderedRp, CashChangeRp: req.CashTenderedRp - after,
		ReceivedAt: time.Now().UTC(), VerifiedByID: req.Actor.ID, VerifiedAt: time.Now().UTC(),
	}
	mov := domain.CashMovement{
		AccountID: "drawer", SessionID: req.Session.ID, Direction: "in",
		AmountRp: after, Kind: "payment_cash", RefID: pay.ID,
		RecordedBy: req.Actor.ID, Role: string(req.Actor.Role), OccurredAt: pay.ReceivedAt,
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, exists := c.Orders[req.OrderID]; exists {
		// idempotent retry of the same offline action: return what committed
		if old.Status == domain.OrderQueued && old.Payment == domain.PaymentVerified && old.Source == "counter" {
			return nil, ErrDuplicate
		}
		return nil, ErrConflict
	}
	c.Payments[o.ID] = append(c.Payments[o.ID], pay)
	now := time.Now().UTC()
	c.OrderSeq++
	o.Code = fmt.Sprintf("P-%05d", c.OrderSeq)
	c.QueueNumber++
	o.QueueNumber = c.QueueNumber
	o.Status = domain.OrderQueued
	o.Payment = domain.PaymentVerified
	o.PaidRp = after
	o.AccessUntil = now.Add(AccessDuration)
	c.Orders[o.ID] = o
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
	mov = req.Ledger.AppendMovement(mov)
	return &CashSaleResult{Order: o, Payment: pay, Movement: mov}, nil
}

// RecordCashPayment settles (fully or partially) an existing order with cash
// (FR66): payment + drawer movement + status change in one commit.
func (c *CustomerStore) RecordCashPayment(ctx context.Context, actor domain.StaffUser, orderID string, cashTenderedRp int64, ledger *CashLedger, now time.Time) (*CashSaleResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cashTenderedRp <= 0 {
		return nil, ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Status != domain.OrderAwaitingPayment && o.Status != domain.OrderAwaitingVerification {
		return nil, &ClaimError{Reason: string(o.Status)}
	}
	if o.Source == "table" {
		// FR102: tunai hanya jalur kasir; meja QRIS-only.
		return nil, &ClaimError{Reason: "table orders are QRIS-only"}
	}
	var amountDue int64
	if o.CashRounding != nil {
		amountDue = o.CashRounding.AfterRp - o.PaidRp
	} else {
		amountDue = o.RemainingDueRp
	}
	// Full settlement expected for cash at counter; partial cash allowed only
	// when tendered is short and staff confirms a partial record (amountDue>0 stays).
	pay := domain.Payment{
		ID: newUUID(), OrderID: o.ID, Method: "cash", AmountRp: cashTenderedRp,
		CashTenderedRp: cashTenderedRp, ReceivedAt: now, VerifiedByID: actor.ID, VerifiedAt: now,
	}
	c.Payments[o.ID] = append(c.Payments[o.ID], pay)
	o.PaidRp += cashTenderedRp
	mov := domain.CashMovement{
		AccountID: "drawer", SessionID: o.OperationalSessionID, Direction: "in",
		AmountRp: cashTenderedRp, Kind: "payment_cash", RefID: pay.ID,
		RecordedBy: actor.ID, Role: string(actor.Role), OccurredAt: now,
	}
	switch {
	case o.PaidRp >= amountDue && amountDue > 0:
		pay.CashChangeRp = cashTenderedRp - amountDue
		pay.AmountRp = amountDue
		o.Payment = domain.PaymentVerified
		o.RemainingDueRp = 0
		c.QueueNumber++
		o.QueueNumber = c.QueueNumber
		o.Status = domain.OrderQueued
		o.AccessUntil = now.Add(AccessDuration)
		mov.AmountRp = amountDue
	case amountDue == 0:
		// should not happen (paid orders are not awaiting), but stay safe
		pay.CashChangeRp = cashTenderedRp
		pay.AmountRp = 0
		mov.AmountRp = 0
	default:
		o.Payment = domain.PaymentPartial
		o.RemainingDueRp = amountDue - o.PaidRp
	}
	if mov.AmountRp > 0 {
		mov = ledger.AppendMovement(mov)
	}
	o.Version++
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
	return &CashSaleResult{Order: o, Payment: pay, Movement: mov}, nil
}
