package application

import (
	"context"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrInvalidDispatch = errors.New("invalid dispatch")
	ErrNotQueued       = errors.New("order is not queued")
	ErrInvalidNote     = errors.New("invalid emergency note")
)

// DispatchRepository and NoteRepository cover the two things staff do when
// the normal flow breaks down: hand a ticket over by hand, and write down an
// order the system could not take.
type DispatchRepository interface {
	LockOrder(ctx context.Context, orderID string) (string, error)
	RequirementExists(ctx context.Context, orderID, groupID string) (bool, error)
	SaveDispatch(ctx context.Context, dispatch domain.WorkDispatch) error
	DispatchesForOrder(ctx context.Context, orderID string) ([]domain.WorkDispatch, error)
	PaperNumberUsed(ctx context.Context, code string) (bool, error)
	ExistingNote(ctx context.Context, noteID string) (*domain.EmergencyNote, error)
	SaveNote(ctx context.Context, note domain.EmergencyNote) error
}

type DispatchService struct {
	transactions TransactionRunner
	repository   DispatchRepository
}

func NewDispatchService(transactions TransactionRunner, repository DispatchRepository) *DispatchService {
	return &DispatchService{transactions: transactions, repository: repository}
}

type DispatchCommand struct {
	DispatchID string
	OrderID    string
	GroupID    string
	Method     string
	ActorID    string
	At         time.Time
}

// Record marks a ticket as handed to a work group. Only queued orders qualify:
// dispatching an unpaid order would put the kitchen to work on food nobody has
// paid for, and dispatching a completed one would duplicate it.
func (s *DispatchService) Record(ctx context.Context, command DispatchCommand) (result domain.WorkDispatch, err error) {
	if command.DispatchID == "" || command.OrderID == "" || command.GroupID == "" || command.ActorID == "" {
		return domain.WorkDispatch{}, ErrInvalidDispatch
	}
	if command.Method != "printed" && command.Method != "manual" {
		return domain.WorkDispatch{}, ErrInvalidDispatch
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		status, err := s.repository.LockOrder(ctx, command.OrderID)
		if err != nil {
			return err
		}
		if domain.OrderStatus(status) != domain.OrderQueued {
			return ErrNotQueued
		}
		exists, err := s.repository.RequirementExists(ctx, command.OrderID, command.GroupID)
		if err != nil {
			return err
		}
		if !exists {
			return ErrInvalidDispatch
		}
		dispatch := domain.WorkDispatch{
			ID: command.DispatchID, OrderID: command.OrderID, GroupID: command.GroupID,
			Method: command.Method, ActorID: command.ActorID, DispatchedAt: command.At.UTC(),
		}
		if err := s.repository.SaveDispatch(ctx, dispatch); err != nil {
			return err
		}
		result = dispatch
		return nil
	})
	return result, err
}

func (s *DispatchService) ForOrder(ctx context.Context, orderID string) (result []domain.WorkDispatch, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		dispatches, err := s.repository.DispatchesForOrder(ctx, orderID)
		if err != nil {
			return err
		}
		result = dispatches
		return nil
	})
	return result, err
}

// AddNote is deliberately idempotent on the note id: the phone that wrote the
// note may be offline and resend it, and a doubled note would show the kitchen
// the same order twice.
func (s *DispatchService) AddNote(ctx context.Context, note domain.EmergencyNote) (result domain.EmergencyNote, err error) {
	if note.ID == "" || note.OrderCode == "" || note.Items == "" || note.CreatedBy == "" {
		return domain.EmergencyNote{}, ErrInvalidNote
	}
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		existing, err := s.repository.ExistingNote(ctx, note.ID)
		if err != nil {
			return err
		}
		if existing != nil {
			result = *existing
			return nil
		}
		note.CreatedAt = note.CreatedAt.UTC()
		if err := s.repository.SaveNote(ctx, note); err != nil {
			return err
		}
		result = note
		return nil
	})
	return result, err
}

// PaperNumberUsed reports whether the code is taken in the open session (same key as the unique index).
func (s *DispatchService) PaperNumberUsed(ctx context.Context, code string) (used bool, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		used, err = s.repository.PaperNumberUsed(ctx, code)
		return err
	})
	return used, err
}
