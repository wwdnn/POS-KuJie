package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/thekujie/server/internal/domain"
)

type CustomerSession struct {
	ID      string
	TableID string
	Token   string
}

type CustomerStore struct {
	mu          sync.Mutex
	Sessions    map[string]CustomerSession
	Orders      map[string]*domain.Order
	BySession   map[string][]string
	Payments    map[string][]domain.Payment
	Refunds     map[string][]domain.Refund
	References  map[string]string
	QueueNumber int64
	OrderSeq    int64
}

func NewCustomerStore() *CustomerStore {
	return &CustomerStore{
		Sessions:   map[string]CustomerSession{},
		Orders:     map[string]*domain.Order{},
		BySession:  map[string][]string{},
		Payments:   map[string][]domain.Payment{},
		Refunds:    map[string][]domain.Refund{},
		References: map[string]string{},
	}
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *CustomerStore) CreateSession(ctx context.Context, tableID string) (CustomerSession, error) {
	if err := ctx.Err(); err != nil {
		return CustomerSession{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if tableID != "" {
		for _, s := range c.Sessions {
			if s.TableID == tableID {
				return s, nil
			}
		}
	}
	s := CustomerSession{ID: newUUID(), TableID: tableID, Token: newUUID()}
	c.Sessions[s.ID] = s
	return s, nil
}

func (c *CustomerStore) SessionByID(ctx context.Context, id string) (CustomerSession, error) {
	if err := ctx.Err(); err != nil {
		return CustomerSession{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.Sessions[id]
	if !ok {
		return CustomerSession{}, ErrNotFound
	}
	return s, nil
}

type OrderingClosedError struct{ Reason string }

func (e *OrderingClosedError) Error() string { return "ordering closed: " + e.Reason }

type RepriceError struct {
	Order    *domain.Order
	Accepted int64
}

func (e *RepriceError) Error() string { return "reprice required" }

func (c *CustomerStore) HasUnpaid(ctx context.Context, sessionID string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range c.BySession[sessionID] {
		o := c.Orders[id]
		if o != nil && (o.Payment == domain.PaymentUnpaid || o.Payment == domain.PaymentPartial) && o.Status != domain.OrderExpired {
			return o.ID, true
		}
	}
	return "", false
}

func (c *CustomerStore) CreateOrder(ctx context.Context, s CustomerSession, sess domain.OperationalSession, catalog CatalogSnapshot, req NewOrder) (*domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if sess.Status != domain.ActiveAccepting {
		return nil, &OrderingClosedError{Reason: string(sess.Status)}
	}
	o := &domain.Order{
		ID:                   req.OrderID,
		CustomerSessionID:    s.ID,
		OperationalSessionID: sess.ID,
		ServiceType:          req.ServiceType,
		Status:               domain.OrderAwaitingPayment,
		Payment:              domain.PaymentUnpaid,
		Version:              1,
	}
	if s.TableID != "" {
		t := catalog.Table(s.TableID)
		if t == nil || !t.Active {
			return nil, ErrNotFound
		}
		o.Table = t
	}
	if req.ServiceType == domain.Takeaway {
		o.TakeawayFeeRp = domain.TakeawayFeeRp
	}
	total := o.TakeawayFeeRp
	for _, li := range req.Items {
		menu := catalog.Menu(li.MenuID)
		if menu == nil || !menu.Active || !menu.Available {
			return nil, ErrNotFound
		}
		item := domain.OrderItem{
			ItemID:      li.ItemID,
			MenuID:      menu.ID,
			Name:        menu.Name,
			Quantity:    li.Quantity,
			Notes:       li.Notes,
			UnitPriceRp: menu.PriceRp,
		}
		if item.Quantity <= 0 || len(li.Notes) > 500 {
			return nil, ErrInvalid
		}
		for _, og := range li.OptionIDs {
			opt := catalog.Option(menu, og)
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
	o.TotalRp = total
	o.RemainingDueRp = total
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.Orders[req.OrderID]; exists {
		return c.Orders[req.OrderID], nil
	}
	if old, ok := c.HasUnpaidLocked(s.ID); ok {
		return c.Orders[old], &ActiveUnpaidError{OrderID: old}
	}
	c.OrderSeq++
	o.Code = fmt.Sprintf("P-%05d", c.OrderSeq)
	now := time.Now().UTC()
	o.Checkout = domain.Checkout{Activated: true, StartedAt: now, DeadlineAt: now.Add(15 * time.Minute)}
	c.Orders[o.ID] = o
	c.BySession[s.ID] = append(c.BySession[s.ID], o.ID)
	return o, nil
}

type ActiveUnpaidError struct{ OrderID string }

func (e *ActiveUnpaidError) Error() string { return "active unpaid order exists" }

func (c *CustomerStore) HasUnpaidLocked(sessionID string) (string, bool) {
	for _, id := range c.BySession[sessionID] {
		o := c.Orders[id]
		if o != nil && (o.Payment == domain.PaymentUnpaid || o.Payment == domain.PaymentPartial) && o.Status != domain.OrderExpired {
			return o.ID, true
		}
	}
	return "", false
}

type ExpiredError struct{ OrderID string }

func (e *ExpiredError) Error() string { return "payment window expired" }

type ClaimError struct{ Reason string }

func (e *ClaimError) Error() string { return "claim rejected: " + e.Reason }

func (c *CustomerStore) ClaimPaid(ctx context.Context, orderID string, now time.Time) (*domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Status == domain.OrderAwaitingVerification {
		return o, nil
	}
	if o.Status != domain.OrderAwaitingPayment {
		return nil, &ClaimError{Reason: string(o.Status)}
	}
	if now.After(o.Checkout.DeadlineAt) {
		o.Status = domain.OrderExpired
		return nil, &ExpiredError{OrderID: o.ID}
	}
	o.Status = domain.OrderAwaitingVerification
	return o, nil
}

func (c *CustomerStore) Order(ctx context.Context, orderID string) (*domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	return o, nil
}

func (c *CustomerStore) OrdersBySession(ctx context.Context, sessionID string) []*domain.Order {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*domain.Order
	for _, id := range c.BySession[sessionID] {
		out = append(out, c.Orders[id])
	}
	return out
}

type VerificationError struct{ Reason string }

func (e *VerificationError) Error() string { return "verification failed: " + e.Reason }

func (c *CustomerStore) VerifyQRIS(ctx context.Context, staffID string, orderID, reference string, amountRp int64, receivedAt, now time.Time) (*domain.Order, []domain.Refund, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, nil, ErrNotFound
	}
	if o.Status != domain.OrderAwaitingVerification {
		return nil, nil, &VerificationError{Reason: "order not awaiting verification"}
	}
	if amountRp <= 0 || reference == "" {
		return nil, nil, ErrInvalid
	}
	if other, used := c.References[reference]; used && other != orderID {
		return nil, nil, &VerificationError{Reason: "reference already used"}
	}
	payment := domain.Payment{
		ID:                newUUID(),
		OrderID:           o.ID,
		AmountRp:          amountRp,
		ProviderReference: reference,
		ReceivedAt:        receivedAt,
		VerifiedByID:      staffID,
		VerifiedAt:        now,
	}
	c.Payments[o.ID] = append(c.Payments[o.ID], payment)
	c.References[reference] = o.ID
	o.PaidRp += amountRp
	var refunds []domain.Refund
	switch {
	case o.PaidRp >= o.TotalRp:
		o.Payment = domain.PaymentVerified
		o.RemainingDueRp = 0
		if o.PaidRp > o.TotalRp {
			r := domain.Refund{ID: newUUID(), OrderID: o.ID, AmountRp: o.PaidRp - o.TotalRp, Reason: "kelebihan pembayaran QRIS", Status: "pending_return"}
			c.Refunds[o.ID] = append(c.Refunds[o.ID], r)
			refunds = append(refunds, r)
		}
		c.QueueNumber++
		o.QueueNumber = c.QueueNumber
		o.Status = domain.OrderQueued
	default:
		o.Payment = domain.PaymentPartial
		o.RemainingDueRp = o.TotalRp - o.PaidRp
	}
	return o, refunds, nil
}

func (c *CustomerStore) VerifyQRISPartialSecond(ctx context.Context, staffID string, orderID, reference string, amountRp int64, receivedAt, now time.Time) (*domain.Order, error) {
	o, _, err := c.VerifyQRIS(ctx, staffID, orderID, reference, amountRp, receivedAt, now)
	if err != nil {
		return nil, err
	}
	return o, nil
}

func (c *CustomerStore) OrdersByStatus(ctx context.Context, status domain.OrderStatus) []*domain.Order {
	if err := ctx.Err(); err != nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*domain.Order
	for _, o := range c.Orders {
		if o.Status == status {
			out = append(out, o)
		}
	}
	return out
}

func (c *CustomerStore) OrderByCode(ctx context.Context, code string) (*domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, o := range c.Orders {
		if o.Code == code {
			return o, nil
		}
	}
	return nil, ErrNotFound
}
