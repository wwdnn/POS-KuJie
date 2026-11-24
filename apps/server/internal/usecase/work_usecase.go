package usecase

import (
	"time"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// WorkUseCase records kitchen progress. Methods take the action transaction (tx), so the
// record, requirement, order completion and change_log commit together or not at all.
type WorkUseCase struct {
	Work *repository.WorkRepository
}

func NewWorkUseCase(w *repository.WorkRepository) *WorkUseCase { return &WorkUseCase{Work: w} }

type RecordProductionCommand struct {
	RecordID, OrderID, GroupID, ActorID string
	Quantity, ExpectedVersion           int64
	At                                  time.Time
}

type RecordDeliveryCommand struct {
	RecordID, OrderID, GroupID, ActorID string
	ExpectedVersion                     int64
	At                                  time.Time
}

type DeliveryResult struct {
	Requirement entity.WorkRequirementView `json:"requirement"`
	Order       *entity.OrderView          `json:"order,omitempty"` // set when this delivery completed the order
}

type DispatchCommand struct {
	DispatchID, OrderID, GroupID, Method, ActorID string
	At                                            time.Time
}

// RecordProduction: lock the requirement (no order lock, as before), optimistic version check.
func (c *WorkUseCase) RecordProduction(tx *gorm.DB, cmd RecordProductionCommand) (entity.WorkRequirementView, error) {
	q, err := c.Work.LockRequirement(tx, cmd.OrderID, cmd.GroupID)
	if err != nil {
		return entity.WorkRequirementView{}, err
	}
	if cmd.RecordID == "" || cmd.ActorID == "" || cmd.Quantity <= 0 || q.Version != cmd.ExpectedVersion ||
		q.CompletedQuantity+cmd.Quantity > q.RequiredQuantity || q.Status == "delivered" {
		return entity.WorkRequirementView{}, model.ErrFulfillmentConflict
	}
	q.CompletedQuantity += cmd.Quantity
	q.Status = "in_progress"
	if q.CompletedQuantity == q.RequiredQuantity {
		q.Status = "completed"
	}
	q.Version++
	rec := entity.FulfillmentRecordView{ID: cmd.RecordID, RequirementID: q.ID, Kind: "production", Quantity: cmd.Quantity, ActorID: cmd.ActorID, CreatedAt: cmd.At}
	if err := c.Work.SaveRecord(tx, rec); err != nil {
		return entity.WorkRequirementView{}, err
	}
	if err := c.Work.SaveRequirement(tx, *q); err != nil {
		return entity.WorkRequirementView{}, err
	}
	return *q, nil
}

// RecordDelivery: lock order row, then requirement (same order as before). The last
// delivery of a fully paid order completes it.
func (c *WorkUseCase) RecordDelivery(tx *gorm.DB, cmd RecordDeliveryCommand) (DeliveryResult, error) {
	var out DeliveryResult
	if err := c.Work.LockQueuedOrder(tx, cmd.OrderID); err != nil {
		return out, err
	}
	q, err := c.Work.LockRequirement(tx, cmd.OrderID, cmd.GroupID)
	if err != nil {
		return out, err
	}
	if cmd.RecordID == "" || cmd.ActorID == "" || q.Version != cmd.ExpectedVersion ||
		q.CompletedQuantity != q.RequiredQuantity || q.DeliveredQuantity != 0 {
		return out, model.ErrFulfillmentConflict
	}
	q.DeliveredQuantity = q.RequiredQuantity
	q.Status = "delivered"
	q.Version++
	rec := entity.FulfillmentRecordView{ID: cmd.RecordID, RequirementID: q.ID, Kind: "delivery", Quantity: q.RequiredQuantity, ActorID: cmd.ActorID, CreatedAt: cmd.At}
	if err := c.Work.SaveRecord(tx, rec); err != nil {
		return out, err
	}
	if err := c.Work.SaveRequirement(tx, *q); err != nil {
		return out, err
	}
	out.Requirement = *q
	all, err := c.Work.AllRequirementsDelivered(tx, cmd.OrderID)
	if err != nil || !all {
		return out, err
	}
	order, err := c.Work.CompleteOrder(tx, cmd.OrderID, cmd.At, cmd.At.Add(accessDuration))
	if err != nil {
		return out, err
	}
	out.Order = &order
	return out, nil
}

// RecordDispatch marks a ticket as handed to a work group. Only queued orders qualify:
// an unpaid order must not reach the kitchen, a completed one would be duplicated.
func (c *WorkUseCase) RecordDispatch(tx *gorm.DB, cmd DispatchCommand) (entity.WorkDispatchView, error) {
	if cmd.DispatchID == "" || cmd.OrderID == "" || cmd.GroupID == "" || cmd.ActorID == "" ||
		(cmd.Method != "printed" && cmd.Method != "manual") {
		return entity.WorkDispatchView{}, model.ErrInvalidDispatch
	}
	status, err := c.Work.LockOrderStatus(tx, cmd.OrderID)
	if err != nil {
		return entity.WorkDispatchView{}, err
	}
	if entity.OrderStatus(status) != entity.OrderQueued {
		return entity.WorkDispatchView{}, model.ErrNotQueued
	}
	exists, err := c.Work.RequirementExists(tx, cmd.OrderID, cmd.GroupID)
	if err != nil {
		return entity.WorkDispatchView{}, err
	}
	if !exists {
		return entity.WorkDispatchView{}, model.ErrInvalidDispatch
	}
	d := entity.WorkDispatchView{ID: cmd.DispatchID, OrderID: cmd.OrderID, GroupID: cmd.GroupID, Method: cmd.Method, ActorID: cmd.ActorID, DispatchedAt: cmd.At.UTC()}
	return d, c.Work.SaveDispatch(tx, d)
}

// AddNote is idempotent on the note id: a phone that resends must not show the kitchen
// the same order twice. The paper number is unique per session (DB index).
func (c *WorkUseCase) AddNote(tx *gorm.DB, n entity.EmergencyNoteView) (entity.EmergencyNoteView, error) {
	if n.ID == "" || n.OrderCode == "" || n.Items == "" || n.CreatedBy == "" {
		return entity.EmergencyNoteView{}, model.ErrInvalidNote
	}
	existing, err := c.Work.ExistingNote(tx, n.ID)
	if err != nil || existing != nil {
		if existing != nil {
			return *existing, nil
		}
		return entity.EmergencyNoteView{}, err
	}
	n.CreatedAt = n.CreatedAt.UTC()
	return n, c.Work.SaveNote(tx, n)
}
