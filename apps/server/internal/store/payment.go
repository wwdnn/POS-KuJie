package store

import (
	"context"
	"time"

	"github.com/thekujie/server/internal/domain"
)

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
