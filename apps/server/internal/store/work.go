package store

import (
	"context"
	"time"

	"github.com/thekujie/server/internal/domain"
)

func progressKey(orderID, groupID string) string { return orderID + "/" + groupID }

func (c *CustomerStore) groupQuantity(o *domain.Order, groupID string) int64 {
	var qty int64
	for _, it := range o.Items {
		if it.WorkGroupID == groupID {
			qty += int64(it.Quantity)
		}
	}
	return qty
}

// RecordProduction tracks produced quantity per work group; produced may not
// exceed the order's effective quantity for that group.
func (c *CustomerStore) RecordProduction(ctx context.Context, orderID, groupID string, quantityDelta int64, expectedVersion int64, now time.Time) (*domain.WorkProgress, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Status != domain.OrderQueued {
		return nil, ErrConflict
	}
	if quantityDelta <= 0 {
		return nil, ErrInvalid
	}
	key := progressKey(orderID, groupID)
	p, ok := c.Progress[key]
	if !ok {
		if c.groupQuantity(o, groupID) == 0 {
			return nil, ErrNotFound
		}
		p = &domain.WorkProgress{OrderID: orderID, GroupID: groupID, Version: 1}
		c.Progress[key] = p
	}
	if p.Version != expectedVersion {
		return nil, ErrConflict
	}
	if p.ProducedQty+quantityDelta > c.groupQuantity(o, groupID) {
		return nil, ErrConflict
	}
	p.ProducedQty += quantityDelta
	p.Version++
	c.Feed.Append("work.progress", key, p.Version, p)
	return p, nil
}

// RecordDelivery marks a group delivered; the order completes only after every
// group holding items is delivered.
func (c *CustomerStore) RecordDelivery(ctx context.Context, orderID, groupID string, expectedVersion int64, now time.Time) (*domain.Order, *domain.WorkProgress, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, nil, ErrNotFound
	}
	if o.Status != domain.OrderQueued {
		return nil, nil, ErrConflict
	}
	key := progressKey(orderID, groupID)
	p, ok := c.Progress[key]
	if !ok {
		if c.groupQuantity(o, groupID) == 0 {
			return nil, nil, ErrNotFound
		}
		p = &domain.WorkProgress{OrderID: orderID, GroupID: groupID, Version: 1}
		c.Progress[key] = p
	}
	if p.Version != expectedVersion {
		return nil, nil, ErrConflict
	}
	need := c.groupQuantity(o, groupID)
	if p.ProducedQty < need || p.DeliveredQty >= need {
		return nil, nil, ErrConflict
	}
	p.DeliveredQty = need
	p.Version++
	c.Feed.Append("work.progress", key, p.Version, p)
	allDone := true
	for _, it := range o.Items {
		g := c.Progress[progressKey(orderID, it.WorkGroupID)]
		if g == nil || g.DeliveredQty < c.groupQuantity(o, it.WorkGroupID) {
			allDone = false
			break
		}
	}
	if allDone {
		o.Status = domain.OrderCompleted
		o.Version++
		c.Feed.Append("order.upsert", o.ID, o.Version, o)
	}
	return o, p, nil
}

// RecordDispatch records that kitchen/bar instructions were sent (printed or manual).
func (c *CustomerStore) RecordDispatch(ctx context.Context, orderID, groupID, method string, now time.Time) (*domain.WorkProgress, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if method != "printed" && method != "manual" {
		return nil, ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	o, ok := c.Orders[orderID]
	if !ok {
		return nil, ErrNotFound
	}
	if o.Status != domain.OrderQueued {
		return nil, ErrConflict
	}
	key := progressKey(orderID, groupID)
	p, ok := c.Progress[key]
	if !ok {
		if c.groupQuantity(o, groupID) == 0 {
			return nil, ErrNotFound
		}
		p = &domain.WorkProgress{OrderID: orderID, GroupID: groupID, Version: 1}
		c.Progress[key] = p
	}
	p.Version++
	c.Feed.Append("work.dispatch", key, p.Version, map[string]any{"order_id": orderID, "group_id": groupID, "method": method, "dispatched_at": now})
	return p, nil
}

// AddEmergencyNote archives an offline paper/emergency record keyed to the
// original order code; it never creates orders or verifies payment.
func (c *CustomerStore) AddEmergencyNote(ctx context.Context, note domain.EmergencyNote) (*domain.EmergencyNote, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if note.ID == "" || note.OrderCode == "" || note.Items == "" {
		return nil, ErrInvalid
	}
	if existing, ok := c.Notes[note.ID]; ok {
		return existing, nil
	}
	c.mu.Lock()
	c.Notes[note.ID] = &note
	c.mu.Unlock()
	c.Feed.Append("emergency.note", note.ID, 1, note)
	return &note, nil
}

func (c *CustomerStore) ProgressFor(ctx context.Context, orderID string) []domain.WorkProgress {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []domain.WorkProgress
	for _, p := range c.Progress {
		if p.OrderID == orderID {
			out = append(out, *p)
		}
	}
	return out
}
