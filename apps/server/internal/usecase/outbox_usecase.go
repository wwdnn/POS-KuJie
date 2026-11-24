package usecase

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

const (
	OutboxMaxAttempts = 8
	outboxBaseDelay   = 30 * time.Second
	outboxMaxDelay    = time.Hour
)

// OutboxUseCase queues and leases outbox jobs. Complete and Fail only act while the worker still
// holds the lease, so a stale worker cannot overwrite a job someone else reclaimed.
type OutboxUseCase struct {
	DB               *gorm.DB
	Log              *logrus.Logger
	Validate         *validator.Validate
	OutboxRepository *repository.OutboxRepository
}

func NewOutboxUseCase(db *gorm.DB, log *logrus.Logger, validate *validator.Validate, r *repository.OutboxRepository) *OutboxUseCase {
	return &OutboxUseCase{DB: db, Log: log, Validate: validate, OutboxRepository: r}
}

func prepareJob(job *model.OutboxJob) (*entity.OutboxJob, error) {
	if job.ID == "" || job.Kind == "" {
		return nil, model.ErrInvalidOutboxJob
	}
	if len(job.Payload) == 0 {
		job.Payload = json.RawMessage("{}")
	}
	return &entity.OutboxJob{ID: job.ID, Kind: job.Kind, Payload: job.Payload}, nil
}

// Enqueue is idempotent by job id (own transaction).
func (c *OutboxUseCase) Enqueue(ctx context.Context, job model.OutboxJob) error {
	e, err := prepareJob(&job)
	if err != nil {
		return err
	}
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	if err := c.OutboxRepository.Enqueue(tx, e); err != nil {
		return err
	}
	return tx.Commit().Error
}

// EnqueueTx joins the caller's transaction, so the job exists exactly when the business write that
// asked for it committed.
func (c *OutboxUseCase) EnqueueTx(tx *gorm.DB, job model.OutboxJob) error {
	e, err := prepareJob(&job)
	if err != nil {
		return err
	}
	return c.OutboxRepository.Enqueue(tx, e)
}

// Claim commits the lease before any job runs, so a crash mid-job leaves a visible lease that
// expires instead of an invisible rolled back one.
func (c *OutboxUseCase) Claim(ctx context.Context, workerID string, limit int, lease time.Duration) ([]model.OutboxJob, error) {
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	rows, err := c.OutboxRepository.Claim(tx, workerID, limit, lease)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit().Error; err != nil {
		return nil, err
	}
	var jobs []model.OutboxJob
	for _, r := range rows {
		jobs = append(jobs, converter.OutboxJobToModel(r))
	}
	return jobs, nil
}

func (c *OutboxUseCase) Complete(ctx context.Context, jobID, workerID string) error {
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	if err := c.OutboxRepository.Complete(tx, jobID, workerID); err != nil {
		return err
	}
	return tx.Commit().Error
}

// Fail schedules the next try with exponential backoff and jitter, or buries the job once attempts
// are used up. attempts counts the try that just failed.
func (c *OutboxUseCase) Fail(ctx context.Context, job model.OutboxJob, workerID, reason string, now time.Time) error {
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	var err error
	if job.Attempts >= OutboxMaxAttempts {
		err = c.OutboxRepository.Bury(tx, job.ID, workerID, reason)
	} else {
		err = c.OutboxRepository.Retry(tx, job.ID, workerID, reason, now.Add(OutboxBackoff(job.Attempts)))
	}
	if err != nil {
		return err
	}
	return tx.Commit().Error
}

// OutboxBackoff doubles from 30s up to 1h, plus up to 20% jitter so a batch of failures from one
// outage does not retry in lockstep.
func OutboxBackoff(attempts int) time.Duration {
	d := outboxBaseDelay
	for i := 1; i < attempts && d < outboxMaxDelay; i++ {
		d *= 2
	}
	d = min(d, outboxMaxDelay)
	return d + time.Duration(rand.Int64N(int64(d)/5+1))
}
