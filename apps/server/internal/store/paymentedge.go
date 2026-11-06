package store

import (
	"context"
	"time"

	"github.com/thekujie/server/internal/domain"
)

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
