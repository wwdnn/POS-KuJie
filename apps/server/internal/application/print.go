package application

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/thekujie/server/internal/domain"
)

var (
	ErrInvalidPrint     = errors.New("invalid print record")
	ErrPrintJobNotFound = errors.New("print job not found")
	// ErrPrintFinal: the job already ended in success or manual. Printing
	// again is a reprint (a new job), never one more attempt on the same job.
	ErrPrintFinal = errors.New("print job already finished")
	// ErrDuplicatePrint is a resent action whose content matches the stored one.
	ErrDuplicatePrint = errors.New("print record already stored")
	// ErrPrintIDConflict is an id reused for different content.
	ErrPrintIDConflict = errors.New("print id reused with different content")
)

const maxPrintPayloadBytes = 16 << 10

type PrintRepository interface {
	OrderExists(ctx context.Context, orderID string) (bool, error)
	LockJob(ctx context.Context, jobID string) (*domain.PrintJob, error)
	SaveJob(ctx context.Context, job domain.PrintJob, actorRole string) error
	Attempt(ctx context.Context, attemptID string) (*domain.PrintAttempt, error)
	LatestState(ctx context.Context, jobID string) (string, error)
	SaveAttempt(ctx context.Context, attempt domain.PrintAttempt, actorRole string) error
	JobsForOrder(ctx context.Context, orderID string) ([]domain.PrintJob, error)
}

type PrintService struct {
	transactions TransactionRunner
	repository   PrintRepository
}

func NewPrintService(transactions TransactionRunner, repository PrintRepository) *PrintService {
	return &PrintService{transactions: transactions, repository: repository}
}

type PrintJobCommand struct {
	domain.PrintJob
	ActorRole string
}

type PrintAttemptCommand struct {
	domain.PrintAttempt
	ActorRole string
}

// RecordJob stores the intent to print. It never touches payment or
// fulfillment: a printer that is down must not change what the order is.
func (s *PrintService) RecordJob(ctx context.Context, command PrintJobCommand) error {
	job := command.PrintJob
	switch {
	case job.ID == "", job.CreatedBy == "", len(job.PrinterAddress) > 100,
		job.Kind != "kitchen_ticket" && job.Kind != "receipt" && job.Kind != "test",
		(job.Kind == "test") != (job.OrderID == ""),
		job.Kind == "test" && job.OriginalJobID != "",
		len(job.Payload) == 0 || len(job.Payload) > maxPrintPayloadBytes || !json.Valid(job.Payload) || job.Payload[0] != '{',
		job.OriginalJobID == job.ID:
		return ErrInvalidPrint
	}
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if existing, err := s.repository.LockJob(ctx, job.ID); err != nil && !errors.Is(err, ErrPrintJobNotFound) {
			return err
		} else if existing != nil {
			if sameJob(*existing, job) {
				return ErrDuplicatePrint
			}
			return ErrPrintIDConflict
		}
		if job.OrderID != "" {
			ok, err := s.repository.OrderExists(ctx, job.OrderID)
			if err != nil {
				return err
			}
			if !ok {
				return ErrOrderNotFound
			}
		}
		if job.OriginalJobID != "" {
			// A reprint repeats a root job of the same order and kind, so the
			// history is one level deep and the ticket number never changes.
			original, err := s.repository.LockJob(ctx, job.OriginalJobID)
			if err != nil {
				if errors.Is(err, ErrPrintJobNotFound) {
					return ErrInvalidPrint
				}
				return err
			}
			if original.OrderID != job.OrderID || original.Kind != job.Kind || original.OriginalJobID != "" {
				return ErrInvalidPrint
			}
		}
		return s.repository.SaveJob(ctx, job, command.ActorRole)
	})
}

// RecordAttempt appends one result reported by the device. success and manual
// end the job. failed and unknown leave it open, and nothing here retries.
func (s *PrintService) RecordAttempt(ctx context.Context, command PrintAttemptCommand) error {
	a := command.PrintAttempt
	switch {
	case a.ID == "", a.JobID == "", a.ActorID == "", a.OccurredAt.IsZero(),
		a.State != "success" && a.State != "failed" && a.State != "unknown" && a.State != "manual",
		len(a.Error) > 500, len(a.Reason) > 500, len(a.Recipient) > 200,
		a.State == "manual" && (a.Reason == "" || a.Recipient == ""),
		a.State != "manual" && (a.Reason != "" || a.Recipient != ""),
		a.State != "failed" && a.State != "unknown" && a.Error != "":
		return ErrInvalidPrint
	}
	a.OccurredAt = a.OccurredAt.UTC()
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if _, err := s.repository.LockJob(ctx, a.JobID); err != nil {
			return err
		}
		if existing, err := s.repository.Attempt(ctx, a.ID); err != nil {
			return err
		} else if existing != nil {
			if existing.JobID == a.JobID && existing.State == a.State && existing.Error == a.Error &&
				existing.Reason == a.Reason && existing.Recipient == a.Recipient && existing.OccurredAt.Equal(a.OccurredAt) {
				return ErrDuplicatePrint
			}
			return ErrPrintIDConflict
		}
		latest, err := s.repository.LatestState(ctx, a.JobID)
		if err != nil {
			return err
		}
		if latest == "success" || latest == "manual" {
			return ErrPrintFinal
		}
		return s.repository.SaveAttempt(ctx, a, command.ActorRole)
	})
}

func (s *PrintService) ForOrder(ctx context.Context, orderID string) (result []domain.PrintJob, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		result, err = s.repository.JobsForOrder(ctx, orderID)
		return err
	})
	return result, err
}

func sameJob(stored, want domain.PrintJob) bool {
	var a, b any
	if json.Unmarshal(stored.Payload, &a) != nil || json.Unmarshal(want.Payload, &b) != nil {
		return false
	}
	return stored.OrderID == want.OrderID && stored.Kind == want.Kind && stored.OriginalJobID == want.OriginalJobID &&
		stored.PrinterAddress == want.PrinterAddress && reflect.DeepEqual(a, b)
}
