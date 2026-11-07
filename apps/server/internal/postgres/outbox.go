package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/thekujie/server/internal/application"
)

type OutboxRepository struct{ transactions *TransactionRunner }

func NewOutboxRepository(transactions *TransactionRunner) *OutboxRepository {
	return &OutboxRepository{transactions: transactions}
}

func (r *OutboxRepository) Enqueue(ctx context.Context, job application.OutboxJob) error {
	_, err := r.transactions.Exec(ctx, `insert into outbox_jobs(id,kind,payload) values($1,$2,$3) on conflict (id) do nothing`, job.ID, job.Kind, job.Payload)
	return err
}

// Claim leases due jobs with SKIP LOCKED so concurrent workers never take the
// same row, and takes over jobs whose worker died (lease expired). attempts is
// counted at claim, so a job that crashes its worker still runs out of tries.
func (r *OutboxRepository) Claim(ctx context.Context, workerID string, limit int, lease time.Duration) ([]application.OutboxJob, error) {
	rows, err := r.transactions.Query(ctx, `update outbox_jobs set status='running', attempts=attempts+1, locked_at=now(), locked_by=$1
		where id in (select id from outbox_jobs
			where (status in ('pending','retry') and available_at<=now())
			   or (status='running' and locked_at < now() - make_interval(secs => $2))
			order by available_at, id limit $3 for update skip locked)
		returning id, kind, payload, attempts`, workerID, lease.Seconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []application.OutboxJob
	for rows.Next() {
		var j application.OutboxJob
		if err := rows.Scan(&j.ID, &j.Kind, &j.Payload, &j.Attempts); err != nil {
			return nil, err
		}
		jobs = append(jobs, j)
	}
	return jobs, rows.Err()
}

func (r *OutboxRepository) Complete(ctx context.Context, jobID, workerID string) error {
	return r.finish(ctx, jobID, workerID, `status='done', completed_at=now(), last_error=''`)
}

func (r *OutboxRepository) Retry(ctx context.Context, jobID, workerID, reason string, at time.Time) error {
	return r.finish(ctx, jobID, workerID, `status='retry', available_at=$4, last_error=$3`, reason, at)
}

func (r *OutboxRepository) Bury(ctx context.Context, jobID, workerID, reason string) error {
	return r.finish(ctx, jobID, workerID, `status='dead', last_error=$3`, reason)
}

// finish is a no-op when the lease was lost: the job already belongs to another
// worker, and every effect is idempotent by job id.
func (r *OutboxRepository) finish(ctx context.Context, jobID, workerID, set string, extra ...any) error {
	args := append([]any{jobID, workerID}, extra...)
	_, err := r.transactions.Exec(ctx, fmt.Sprintf(`update outbox_jobs set %s, locked_at=null, locked_by=null where id=$1 and locked_by=$2 and status='running'`, set), args...)
	return err
}

var _ application.OutboxRepository = (*OutboxRepository)(nil)
