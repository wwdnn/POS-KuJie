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
		o.AccessUntil = now.Add(AccessDuration)
		o.Version++
		c.Feed.Append("order.upsert", o.ID, o.Version, o)
		return nil, &ExpiredError{OrderID: o.ID}
	}
	o.Status = domain.OrderAwaitingVerification
	o.Version++
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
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

func (c *CustomerStore) OrderAccessible(ctx context.Context, orderID string, now time.Time) (*domain.Order, error) {
	o, err := c.Order(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if !o.AccessUntil.IsZero() && now.After(o.AccessUntil) {
		return nil, ErrNotFound
	}
	return o, nil
}

func (c *CustomerStore) OrdersBySession(ctx context.Context, sessionID string) []*domain.Order {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*domain.Order
	for _, id := range c.BySession[sessionID] {
		if o := c.Orders[id]; o != nil {
			out = append(out, o)
		}
	}
	// Counter orders do not have a customer session; include by operational session.
	for _, o := range c.Orders {
		if o.OperationalSessionID == sessionID && o.CustomerSessionID == "" {
			out = append(out, o)
		}
	}
	return out
}

func (c *CustomerStore) PaymentsForSession(ctx context.Context, sessionID string) []domain.Payment {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []domain.Payment{}
	for orderID, rows := range c.Payments {
		if o := c.Orders[orderID]; o != nil && o.OperationalSessionID == sessionID {
			out = append(out, rows...)
		}
	}
	return out
}

func (c *CustomerStore) RefundsForSession(ctx context.Context, sessionID string) []domain.Refund {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []domain.Refund{}
	for orderID, rows := range c.Refunds {
		if o := c.Orders[orderID]; o != nil && o.OperationalSessionID == sessionID {
			out = append(out, rows...)
		}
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
		o.AccessUntil = now.Add(AccessDuration)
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
	o.Version++
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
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

func (c *CustomerStore) MarkNotFound(ctx context.Context, orderID string, now time.Time) (*domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Status != domain.OrderAwaitingVerification {
		return nil, &ClaimError{Reason: "order not awaiting verification"}
	}
	o.Payment = domain.PaymentNotFound
	o.AccessUntil = now.Add(AccessDuration)
	o.Version++
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
	return o, nil
}

func (c *CustomerStore) CancelNotFound(ctx context.Context, orderID, reason string, now time.Time) (*domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Payment != domain.PaymentNotFound {
		return nil, &ClaimError{Reason: "payment not marked not found"}
	}
	o.Status = domain.OrderCancelled
	o.CancelReason = reason
	o.AccessUntil = now.Add(AccessDuration)
	o.Version++
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
	return o, nil
}

func (c *CustomerStore) HandleLatePayment(ctx context.Context, staffID, orderID, reference string, amountRp int64, receivedAt, now time.Time) (*domain.Order, []domain.Refund, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, nil, ErrNotFound
	}
	if o.Status != domain.OrderExpired && o.Payment != domain.PaymentNotFound {
		return nil, nil, &VerificationError{Reason: "order not in late-payment state"}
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
	o.Payment = domain.PaymentLateArrival
	var refunds []domain.Refund
	if o.PaidRp >= o.TotalRp {
		c.QueueNumber++
		o.QueueNumber = c.QueueNumber
		o.Status = domain.OrderQueued
		if o.PaidRp > o.TotalRp {
			r := domain.Refund{ID: newUUID(), OrderID: o.ID, AmountRp: o.PaidRp - o.TotalRp, Reason: "kelebihan pembayaran QRIS (terlambat)", Status: "pending_return"}
			c.Refunds[o.ID] = append(c.Refunds[o.ID], r)
			refunds = append(refunds, r)
		}
	}
	return o, refunds, nil
}

func (c *CustomerStore) LinkDoublePayment(ctx context.Context, staffID, orderID, reference string, now time.Time) (*domain.Order, []domain.Refund, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, nil, ErrNotFound
	}
	if other, used := c.References[reference]; used && other != orderID {
		return nil, nil, &VerificationError{Reason: "reference already used"}
	}
	p := domain.Payment{
		ID:                newUUID(),
		OrderID:           o.ID,
		AmountRp:          0,
		ProviderReference: reference,
		ReceivedAt:        now,
		VerifiedByID:      staffID,
		VerifiedAt:        now,
	}
	c.Payments[o.ID] = append(c.Payments[o.ID], p)
	c.References[reference] = o.ID
	r := domain.Refund{ID: newUUID(), OrderID: o.ID, AmountRp: p.AmountRp, Reason: "pembayaran ganda", Status: "pending_return"}
	c.Refunds[o.ID] = append(c.Refunds[o.ID], r)
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
	return o, []domain.Refund{r}, nil
}

func (c *CustomerStore) CompleteRefund(ctx context.Context, staffID, refundID, method, ref string, now time.Time) (*domain.Refund, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if method == "" {
		return nil, ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for oid := range c.Refunds {
		for i := range c.Refunds[oid] {
			r := &c.Refunds[oid][i]
			if r.ID == refundID && !r.MarkedDone {
				r.MarkedDone = true
				r.Status = "done"
				r.DoneBy = staffID
				r.DoneAt = now
				r.DoneMethod = method
				r.DoneRef = ref
				return r, nil
			}
		}
	}
	return nil, ErrNotFound
}

func (c *CustomerStore) AddCorrection(ctx context.Context, staffID, orderID, reason, kind string, amountRp int64, itemLines string, now time.Time) (*domain.Order, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if reason == "" || kind == "" {
		return nil, ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Payment != domain.PaymentVerified || o.Status == domain.OrderCancelled {
		return nil, &ClaimError{Reason: "order not paid"}
	}
	cor := domain.Correction{
		ID:        newUUID(),
		OrderID:   o.ID,
		CreatedBy: staffID,
		Reason:    reason,
		Kind:      kind,
		AmountRp:  amountRp,
		ItemLines: itemLines,
		CreatedAt: now,
	}
	o.Corrections = append(o.Corrections, cor)
	if kind == "item_replacement_cheaper" {
		r := domain.Refund{ID: newUUID(), OrderID: o.ID, AmountRp: -amountRp, Reason: "selisih penggantian lebih murah: " + reason, Status: "pending_return"}
		c.Refunds[o.ID] = append(c.Refunds[o.ID], r)
	}
	o.Version++
	c.Feed.Append("order.upsert", o.ID, o.Version, o)
	return o, nil
}

func (c *CustomerStore) RefundsFor(ctx context.Context, orderID string) []domain.Refund {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]domain.Refund{}, c.Refunds[orderID]...)
	return out
}
