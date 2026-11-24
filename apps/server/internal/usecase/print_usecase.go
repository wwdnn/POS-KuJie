package usecase

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"

	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

const maxPrintPayloadBytes = 16 << 10

// PrintUseCase: print job and attempt records. Record methods take the action transaction
// (tx), so the row, change_log and audit commit together. ponytail: a print record needs
// no outbox yet; T106/T107 add the hook here if sync must see print state.
type PrintUseCase struct {
	DB    *gorm.DB
	Log   *logrus.Logger
	Print *repository.PrintRepository
}

func NewPrintUseCase(db *gorm.DB, log *logrus.Logger, p *repository.PrintRepository) *PrintUseCase {
	return &PrintUseCase{DB: db, Log: log, Print: p}
}

// RecordJob stores the intent to print. It never touches payment or fulfillment: a printer
// that is down must not change what the order is.
func (c *PrintUseCase) RecordJob(tx *gorm.DB, job entity.PrintJob) error {
	switch {
	case job.ID == "", job.CreatedBy == "", len(job.PrinterAddress) > 100,
		job.Kind != "kitchen_ticket" && job.Kind != "receipt" && job.Kind != "test",
		(job.Kind == "test") != (job.OrderID == ""),
		job.Kind == "test" && job.OriginalJobID != "",
		len(job.Payload) == 0 || len(job.Payload) > maxPrintPayloadBytes || !json.Valid(job.Payload) || job.Payload[0] != '{',
		job.OriginalJobID == job.ID:
		return model.ErrInvalidPrint
	}
	if existing, err := c.Print.LockJob(tx, job.ID); err != nil && !errors.Is(err, model.ErrPrintJobNotFound) {
		return err
	} else if existing != nil {
		if sameJob(*existing, job) {
			return model.ErrDuplicatePrint
		}
		return model.ErrPrintIDConflict
	}
	if job.OrderID != "" {
		ok, err := c.Print.OrderExists(tx, job.OrderID)
		if err != nil {
			return err
		}
		if !ok {
			return model.ErrOrderNotFound
		}
	}
	if job.OriginalJobID != "" {
		// A reprint repeats a root job of the same order and kind, so the history is one
		// level deep and the ticket number never changes.
		original, err := c.Print.LockJob(tx, job.OriginalJobID)
		if err != nil {
			if errors.Is(err, model.ErrPrintJobNotFound) {
				return model.ErrInvalidPrint
			}
			return err
		}
		if original.OrderID != job.OrderID || original.Kind != job.Kind || original.OriginalJobID != "" {
			return model.ErrInvalidPrint
		}
	}
	return c.Print.SaveJob(tx, job)
}

// RecordAttempt appends one result reported by the device. success and manual end the job.
// failed and unknown leave it open, and nothing here retries.
func (c *PrintUseCase) RecordAttempt(tx *gorm.DB, a entity.PrintAttempt) error {
	switch {
	case a.ID == "", a.JobID == "", a.ActorID == "", a.OccurredAt.IsZero(),
		a.State != "success" && a.State != "failed" && a.State != "unknown" && a.State != "manual",
		len(a.Error) > 500, len(a.Reason) > 500, len(a.Recipient) > 200,
		a.State == "manual" && (a.Reason == "" || a.Recipient == ""),
		a.State != "manual" && (a.Reason != "" || a.Recipient != ""),
		a.State != "failed" && a.State != "unknown" && a.Error != "":
		return model.ErrInvalidPrint
	}
	a.OccurredAt = a.OccurredAt.UTC()
	if _, err := c.Print.LockJob(tx, a.JobID); err != nil {
		return err
	}
	if existing, err := c.Print.Attempt(tx, a.ID); err != nil {
		return err
	} else if existing != nil {
		if existing.JobID == a.JobID && existing.State == a.State && existing.Error == a.Error &&
			existing.Reason == a.Reason && existing.Recipient == a.Recipient && existing.OccurredAt.Equal(a.OccurredAt) {
			return model.ErrDuplicatePrint
		}
		return model.ErrPrintIDConflict
	}
	latest, err := c.Print.LatestState(tx, a.JobID)
	if err != nil {
		return err
	}
	if latest == "success" || latest == "manual" {
		return model.ErrPrintFinal
	}
	return c.Print.SaveAttempt(tx, a)
}

func (c *PrintUseCase) ForOrder(ctx context.Context, orderID string) ([]entity.PrintJob, error) {
	out, err := c.Print.JobsForOrder(c.DB.WithContext(ctx), orderID)
	if err != nil {
		c.Log.WithError(err).Error("print history failed")
		return nil, model.ProblemInternal("Kesalahan server", "Riwayat cetak tidak dapat dibaca.")
	}
	return out, nil
}

func sameJob(stored, want entity.PrintJob) bool {
	var a, b any
	if json.Unmarshal(stored.Payload, &a) != nil || json.Unmarshal(want.Payload, &b) != nil {
		return false
	}
	return stored.OrderID == want.OrderID && stored.Kind == want.Kind && stored.OriginalJobID == want.OriginalJobID &&
		stored.PrinterAddress == want.PrinterAddress && reflect.DeepEqual(a, b)
}
