package application

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"time"
)

const (
	OutboxMaxAttempts = 8
	outboxBaseDelay   = 30 * time.Second
	outboxMaxDelay    = time.Hour
)

var ErrInvalidOutboxJob = errors.New("outbox job needs id and kind")

type OutboxJob struct {
	ID       string
	Kind     string
	Payload  json.RawMessage
	Attempts int
}

// OutboxRepository: Claim leases due jobs (or jobs whose lease expired) to one
// worker. Complete and Fail only act while that worker still holds the lease,
// so a stale worker cannot overwrite a job someone else reclaimed.
type OutboxRepository interface {
	Enqueue(ctx context.Context, job OutboxJob) error
	Claim(ctx context.Context, workerID string, limit int, lease time.Duration) ([]OutboxJob, error)
	Complete(ctx context.Context, jobID, workerID string) error
	Retry(ctx context.Context, jobID, workerID, reason string, at time.Time) error
	Bury(ctx context.Context, jobID, workerID, reason string) error
}

type OutboxService struct {
	transactions TransactionRunner
	repository   OutboxRepository
}

func NewOutboxService(transactions TransactionRunner, repository OutboxRepository) *OutboxService {
	return &OutboxService{transactions: transactions, repository: repository}
}

// Enqueue is idempotent by job id and joins the caller's transaction, so the
// job exists exactly when the business write that asked for it committed.
func (s *OutboxService) Enqueue(ctx context.Context, job OutboxJob) error {
	if job.ID == "" || job.Kind == "" {
		return ErrInvalidOutboxJob
	}
	if len(job.Payload) == 0 {
		job.Payload = json.RawMessage("{}")
	}
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		return s.repository.Enqueue(ctx, job)
	})
}

// Claim commits the lease before any job runs, so a crash mid-job leaves a
// visible lease that expires instead of an invisible rolled back one.
func (s *OutboxService) Claim(ctx context.Context, workerID string, limit int, lease time.Duration) (jobs []OutboxJob, err error) {
	err = s.transactions.WithinTransaction(ctx, func(ctx context.Context) (err error) {
		jobs, err = s.repository.Claim(ctx, workerID, limit, lease)
		return err
	})
	return jobs, err
}

func (s *OutboxService) Complete(ctx context.Context, jobID, workerID string) error {
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		return s.repository.Complete(ctx, jobID, workerID)
	})
}

// Fail schedules the next try with exponential backoff and jitter, or buries
// the job once attempts are used up. attempts counts the try that just failed.
func (s *OutboxService) Fail(ctx context.Context, job OutboxJob, workerID, reason string, now time.Time) error {
	return s.transactions.WithinTransaction(ctx, func(ctx context.Context) error {
		if job.Attempts >= OutboxMaxAttempts {
			return s.repository.Bury(ctx, job.ID, workerID, reason)
		}
		return s.repository.Retry(ctx, job.ID, workerID, reason, now.Add(OutboxBackoff(job.Attempts)))
	})
}

// OutboxBackoff doubles from 30s up to 1h, plus up to 20% jitter so a batch of
// failures from one outage does not retry in lockstep.
func OutboxBackoff(attempts int) time.Duration {
	d := outboxBaseDelay
	for i := 1; i < attempts && d < outboxMaxDelay; i++ {
		d *= 2
	}
	d = min(d, outboxMaxDelay)
	return d + time.Duration(rand.Int64N(int64(d)/5+1))
}
