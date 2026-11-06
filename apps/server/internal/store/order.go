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
	Feed        *SyncFeed
	Progress    map[string]*domain.WorkProgress
	Notes       map[string]*domain.EmergencyNote
}

func NewCustomerStore() *CustomerStore {
	return &CustomerStore{
		Sessions:   map[string]CustomerSession{},
		Orders:     map[string]*domain.Order{},
		BySession:  map[string][]string{},
		Payments:   map[string][]domain.Payment{},
		Refunds:    map[string][]domain.Refund{},
		References: map[string]string{},
		Feed:       NewSyncFeed(),
		Progress:   map[string]*domain.WorkProgress{},
		Notes:      map[string]*domain.EmergencyNote{},
	}
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ActiveOrders lists orders in this session that still block closing (FR73).
func (c *CustomerStore) ActiveOrders(ctx context.Context, sessionID string) []domain.Order {
	if err := ctx.Err(); err != nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []domain.Order{}
	for _, o := range c.Orders {
		if o.OperationalSessionID != sessionID {
			continue
		}
		if o.Status == domain.OrderAwaitingPayment || o.Status == domain.OrderAwaitingVerification {
			out = append(out, *o)
		}
	}
	return out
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

const AccessDuration = 5 * time.Hour

func orderBlocksNew(o *domain.Order) bool {
	if o == nil || o.Status == domain.OrderExpired || o.Status == domain.OrderCancelled {
		return false
	}
	if o.Payment == domain.PaymentNotFound && o.Status == domain.OrderAwaitingVerification {
		return false
	}
	return o.Payment == domain.PaymentUnpaid || o.Payment == domain.PaymentPartial
}

func (c *CustomerStore) HasUnpaid(ctx context.Context, sessionID string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range c.BySession[sessionID] {
		if orderBlocksNew(c.Orders[id]) {
			return id, true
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
			WorkGroupID: menu.WorkGroupID,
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
	now := time.Now().UTC()
	for _, id := range c.BySession[s.ID] {
		old := c.Orders[id]
		if old != nil && old.Status == domain.OrderAwaitingPayment && now.After(old.Checkout.DeadlineAt) {
			old.Status = domain.OrderExpired
			old.AccessUntil = now.Add(AccessDuration)
		}
	}
	c.OrderSeq++
	o.Code = fmt.Sprintf("P-%05d", c.OrderSeq)
	o.Checkout = domain.Checkout{Activated: true, StartedAt: now, DeadlineAt: now.Add(15 * time.Minute)}
	o.AccessUntil = now.Add(AccessDuration)
	c.Orders[o.ID] = o
	c.BySession[s.ID] = append(c.BySession[s.ID], o.ID)
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
	return o, nil
}

type ActiveUnpaidError struct{ OrderID string }

func (e *ActiveUnpaidError) Error() string { return "active unpaid order exists" }

func (c *CustomerStore) HasUnpaidLocked(sessionID string) (string, bool) {
	for _, id := range c.BySession[sessionID] {
		if orderBlocksNew(c.Orders[id]) {
			return id, true
		}
	}
	return "", false
}

type ExpiredError struct{ OrderID string }

func (e *ExpiredError) Error() string { return "payment window expired" }

type ClaimError struct{ Reason string }

func (e *ClaimError) Error() string { return "claim rejected: " + e.Reason }
