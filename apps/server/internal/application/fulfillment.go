package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var ErrFulfillmentConflict = errors.New("fulfillment conflict")

type FulfillmentRepository interface {
	LockOrder(context.Context, string) error
	LockRequirement(context.Context, string, string) (*domain.WorkRequirement, error)
	SaveRecord(context.Context, domain.FulfillmentRecord) error
	SaveRequirement(context.Context, domain.WorkRequirement) error
	AllRequirementsDelivered(context.Context, string) (bool, error)
	CompleteOrder(context.Context, string, time.Time) (domain.Order, error)
}

type RecordProductionCommand struct {
	RecordID        string
	OrderID         string
	GroupID         string
	ActorID         string
	Quantity        int64
	ExpectedVersion int64
	At              time.Time
}

type RecordDeliveryCommand struct {
	RecordID        string
	OrderID         string
	GroupID         string
	ActorID         string
	ExpectedVersion int64
	At              time.Time
}

type DeliveryResult struct {
	Requirement domain.WorkRequirement
	Order       domain.Order
}

type FulfillmentService struct {
	transactions TransactionRunner
	repository   FulfillmentRepository
}

func NewFulfillmentService(transactions TransactionRunner, repository FulfillmentRepository) *FulfillmentService {
	return &FulfillmentService{transactions: transactions, repository: repository}
}

func (s *FulfillmentService) RecordProduction(ctx context.Context, command RecordProductionCommand) (result domain.WorkRequirement, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		requirement, err := s.repository.LockRequirement(ctx, command.OrderID, command.GroupID)
		if err != nil {
			return err
		}
		if command.RecordID == "" || command.ActorID == "" || command.Quantity <= 0 || requirement.Version != command.ExpectedVersion || requirement.CompletedQuantity+command.Quantity > requirement.RequiredQuantity || requirement.Status == "delivered" {
			return ErrFulfillmentConflict
		}
		requirement.CompletedQuantity += command.Quantity
		requirement.Status = "in_progress"
		if requirement.CompletedQuantity == requirement.RequiredQuantity {
			requirement.Status = "completed"
		}
		requirement.Version++
		record := domain.FulfillmentRecord{ID: command.RecordID, RequirementID: requirement.ID, Kind: "production", Quantity: command.Quantity, ActorID: command.ActorID, CreatedAt: command.At}
		if err := s.repository.SaveRecord(ctx, record); err != nil {
			return err
		}
		if err := s.repository.SaveRequirement(ctx, *requirement); err != nil {
			return err
		}
		result = *requirement
		return nil
	})
	return result, err
}

func (s *FulfillmentService) RecordDelivery(ctx context.Context, command RecordDeliveryCommand) (result DeliveryResult, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.repository.LockOrder(ctx, command.OrderID); err != nil {
			return err
		}
		requirement, err := s.repository.LockRequirement(ctx, command.OrderID, command.GroupID)
		if err != nil {
			return err
		}
		if command.RecordID == "" || command.ActorID == "" || requirement.Version != command.ExpectedVersion || requirement.CompletedQuantity != requirement.RequiredQuantity || requirement.DeliveredQuantity != 0 {
			return ErrFulfillmentConflict
		}
		requirement.DeliveredQuantity = requirement.RequiredQuantity
		requirement.Status = "delivered"
		requirement.Version++
		record := domain.FulfillmentRecord{ID: command.RecordID, RequirementID: requirement.ID, Kind: "delivery", Quantity: requirement.RequiredQuantity, ActorID: command.ActorID, CreatedAt: command.At}
		if err := s.repository.SaveRecord(ctx, record); err != nil {
			return err
		}
		if err := s.repository.SaveRequirement(ctx, *requirement); err != nil {
			return err
		}
		result.Requirement = *requirement
		allDelivered, err := s.repository.AllRequirementsDelivered(ctx, command.OrderID)
		if err != nil {
			return err
		}
		if allDelivered {
			result.Order, err = s.repository.CompleteOrder(ctx, command.OrderID, command.At)
			return err
		}
		return nil
	})
	return result, err
}
