package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var ErrNotAwaitingKitchen = errors.New("reserve order is not waiting for kitchen confirmation")

// ReserveRepository covers the reserve-only paths: the kitchen decision (FR19,
// FR20) and the cashier's list of paid, unreleased reserves (FR25).
type ReserveRepository interface {
	LockOrder(ctx context.Context, orderID string) (*domain.Order, error)
	// SaveDecision applies the final state; removed lines leave order_items and are kept as a record.
	SaveDecision(ctx context.Context, order domain.Order, removed []domain.OrderItem, actorID string, at time.Time) error
	PaidUnreleased(ctx context.Context, search string, after *Cursor, limit int) ([]*domain.Order, error)
}

type ReserveService struct {
	transactions TransactionRunner
	repository   ReserveRepository
}

func NewReserveService(transactions TransactionRunner, repository ReserveRepository) *ReserveService {
	return &ReserveService{transactions: transactions, repository: repository}
}

type ConfirmReserveCommand struct {
	OrderID            string
	ExpectedVersion    int64
	UnavailableItemIDs []string
	ActorID            string
	At                 time.Time
}

// ConfirmReserve is the kitchen's answer (FR20). No unavailable items: the
// guest may pay now (15 minute window starts here, FR19). Some: those lines
// drop out and the total is recomputed. All: the order is cancelled, nothing
// was paid so nothing is refunded. Version guards two cashiers answering at once.
func (s *ReserveService) ConfirmReserve(ctx context.Context, c ConfirmReserveCommand) (result domain.Order, err error) {
	if c.OrderID == "" || c.ActorID == "" {
		return domain.Order{}, ErrInvalidAction
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		order, err := s.repository.LockOrder(ctx, c.OrderID)
		if err != nil {
			return err
		}
		if order.ServiceType != domain.Reserve {
			return ErrNotReserve
		}
		if order.Status != domain.OrderAwaitingKitchen {
			return ErrNotAwaitingKitchen
		}
		if order.Version != c.ExpectedVersion {
			return ErrVersionConflict
		}
		gone := map[string]bool{}
		for _, id := range c.UnavailableItemIDs {
			if gone[id] {
				return ErrInvalidAction
			}
			gone[id] = true
		}
		var kept, removed []domain.OrderItem
		for _, item := range order.Items {
			if gone[item.ItemID] {
				removed = append(removed, item)
				delete(gone, item.ItemID)
			} else {
				kept = append(kept, item)
			}
		}
		if len(gone) != 0 { // an id that is not a line of this order
			return ErrInvalidAction
		}
		order.Items = kept
		order.TotalRp = 0
		for _, item := range kept {
			order.TotalRp += item.LineTotalRp
		}
		order.RemainingDueRp = order.TotalRp
		at := c.At.UTC()
		if len(kept) == 0 {
			order.Status, order.CancelReason = domain.OrderCancelled, "Item reserve tidak tersedia"
		} else {
			order.Status = domain.OrderAwaitingPayment
			order.Checkout = domain.Checkout{Activated: true, StartedAt: at, DeadlineAt: at.Add(15 * time.Minute)}
		}
		order.Version++
		if err := s.repository.SaveDecision(ctx, *order, removed, c.ActorID, at); err != nil {
			return err
		}
		result = *order
		return nil
	})
	return result, err
}

// PaidUnreleased lists reserve_paid orders oldest first (FR25), paged by (created_at, id).
func (s *ReserveService) PaidUnreleased(ctx context.Context, search string, after *Cursor, limit int) (result []*domain.Order, next *Cursor, err error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.PaidUnreleased(ctx, search, after, limit+1)
		if err == nil && len(result) > limit {
			result = result[:limit]
			next = &Cursor{At: result[limit-1].CreatedAt, ID: result[limit-1].ID}
		}
		return err
	})
	return result, next, err
}
