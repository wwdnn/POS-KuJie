package usecase

import (
	"context"
	"time"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

type ReserveUseCase struct {
	DB   *gorm.DB
	Repo *repository.ReserveRepository
}

func NewReserveUseCase(db *gorm.DB, r *repository.ReserveRepository) *ReserveUseCase {
	return &ReserveUseCase{DB: db, Repo: r}
}

type ConfirmReserveCommand struct {
	OrderID            string
	ExpectedVersion    int64
	UnavailableItemIDs []string
	ActorID            string
	At                 time.Time
}

func (c *ReserveUseCase) Confirm(tx *gorm.DB, cmd ConfirmReserveCommand) (*entity.OrderView, error) {
	if cmd.OrderID == "" || cmd.ActorID == "" {
		return nil, model.ErrInvalidAction
	}

	o, err := c.Repo.Payments.LockOrder(tx, cmd.OrderID)
	if err != nil {
		return nil, err
	}
	if o.ServiceType != entity.Reserve {
		return nil, model.ErrNotReserve
	}
	if o.Status != entity.OrderAwaitingKitchen {
		return nil, model.ErrNotAwaitingKitchen
	}
	if o.Version != cmd.ExpectedVersion {
		return nil, model.ErrVersionConflict
	}

	gone := map[string]bool{}
	for _, id := range cmd.UnavailableItemIDs {
		if gone[id] {
			return nil, model.ErrInvalidAction
		}
		gone[id] = true
	}

	var kept, removed []entity.OrderItemView
	for _, item := range o.Items {
		if gone[item.ItemID] {
			removed = append(removed, item)
			delete(gone, item.ItemID)
		} else {
			kept = append(kept, item)
		}
	}
	if len(gone) > 0 {
		return nil, model.ErrInvalidAction
	}

	o.Items, o.TotalRp = kept, 0
	for _, item := range kept {
		o.TotalRp += item.LineTotalRp
	}
	o.RemainingDueRp = o.TotalRp
	at := cmd.At.UTC()

	if len(kept) == 0 {
		o.Status, o.CancelReason = entity.OrderCancelled, "Item reserve tidak tersedia"
	} else {
		o.Status = entity.OrderAwaitingPayment
		o.Checkout = entity.Checkout{Activated: true, StartedAt: at, DeadlineAt: at.Add(15 * time.Minute)}
	}
	o.Version++

	if err := c.Repo.SaveDecision(tx, *o, removed, cmd.ActorID, at); err != nil {
		return nil, err
	}

	return o, nil
}

func (c *ReserveUseCase) List(ctx context.Context, search string, after *model.Cursor, limit int) ([]*entity.OrderView, *model.Cursor, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := c.Repo.PaidUnreleased(c.DB.WithContext(ctx), search, after, limit+1)
	if err != nil {
		return nil, nil, err
	}
	var next *model.Cursor
	if len(rows) > limit {
		rows = rows[:limit]
		next = &model.Cursor{At: rows[limit-1].CreatedAt, ID: rows[limit-1].ID}
	}
	return rows, next, nil
}
