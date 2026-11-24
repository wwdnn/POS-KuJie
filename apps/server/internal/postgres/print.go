package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type PrintRepository struct {
	transactions *TransactionRunner
}

func NewPrintRepository(transactions *TransactionRunner) *PrintRepository {
	return &PrintRepository{transactions: transactions}
}

func (r *PrintRepository) OrderExists(ctx context.Context, orderID string) (bool, error) {
	var ok bool
	err := r.transactions.QueryRow(ctx, `select exists(select 1 from orders where id=$1)`, orderID).Scan(&ok)
	return ok, err
}

// LockJob holds the job row so two attempts for one job are decided in order.
func (r *PrintRepository) LockJob(ctx context.Context, jobID string) (*domain.PrintJob, error) {
	var job domain.PrintJob
	err := r.transactions.QueryRow(ctx, `select id,coalesce(order_id,''),kind,payload,coalesce(original_job_id,''),printer_address,created_by,created_at
		from print_jobs where id=$1 for update`, jobID).Scan(
		&job.ID, &job.OrderID, &job.Kind, &job.Payload, &job.OriginalJobID, &job.PrinterAddress, &job.CreatedBy, &job.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, application.ErrPrintJobNotFound
	}
	return &job, err
}

func (r *PrintRepository) SaveJob(ctx context.Context, job domain.PrintJob, actorRole string) error {
	if _, err := r.transactions.Exec(ctx, `insert into print_jobs(id,order_id,kind,payload,original_job_id,printer_address,created_by)
		values($1,nullif($2,''),$3,$4,nullif($5,''),$6,$7)`,
		job.ID, job.OrderID, job.Kind, job.Payload, job.OriginalJobID, job.PrinterAddress, job.CreatedBy); err != nil {
		return err
	}
	return r.publish(ctx, job.ID, "print.job", job.CreatedBy, actorRole)
}

func (r *PrintRepository) Attempt(ctx context.Context, attemptID string) (*domain.PrintAttempt, error) {
	var a domain.PrintAttempt
	err := r.transactions.QueryRow(ctx, `select id,job_id,state,error,reason,recipient,actor_id,occurred_at from print_attempts where id=$1`, attemptID).Scan(
		&a.ID, &a.JobID, &a.State, &a.Error, &a.Reason, &a.Recipient, &a.ActorID, &a.OccurredAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (r *PrintRepository) LatestState(ctx context.Context, jobID string) (string, error) {
	var state string
	err := r.transactions.QueryRow(ctx, `select coalesce((select state from print_attempts where job_id=$1 order by recorded_at desc, id desc limit 1),'pending')`, jobID).Scan(&state)
	return state, err
}

func (r *PrintRepository) SaveAttempt(ctx context.Context, a domain.PrintAttempt, actorRole string) error {
	if _, err := r.transactions.Exec(ctx, `insert into print_attempts(id,job_id,state,error,reason,recipient,actor_id,occurred_at,recorded_at)
		values($1,$2,$3,$4,$5,$6,$7,$8,clock_timestamp())`, a.ID, a.JobID, a.State, a.Error, a.Reason, a.Recipient, a.ActorID, a.OccurredAt); err != nil {
		return err
	}
	return r.publish(ctx, a.JobID, "print.attempt", a.ActorID, actorRole)
}

// publish writes the change feed entry (so a second tablet sees the print
// state) and the audit row in the caller's transaction.
func (r *PrintRepository) publish(ctx context.Context, jobID, operation, actorID, actorRole string) error {
	if _, err := r.transactions.Exec(ctx, `with p as (update publication_state set position=position+1 where id=true returning position)
		insert into change_log(position,entity_type,entity_id,operation,payload)
		select p.position,'print',j.id,$2,jsonb_build_object('job_id',j.id,'order_id',coalesce(j.order_id,''),'kind',j.kind,
			'status',coalesce((select state from print_attempts where job_id=j.id order by recorded_at desc, id desc limit 1),'pending'))
		from p, print_jobs j where j.id=$1`, jobID, operation); err != nil {
		return err
	}
	_, err := r.transactions.Exec(ctx, `insert into audit_log(actor_id,actor_role,action,entity_type,entity_id) values($1,$2,$3,'print',$4)`,
		actorID, actorRole, operation, jobID)
	return err
}

func (r *PrintRepository) JobsForOrder(ctx context.Context, orderID string) ([]domain.PrintJob, error) {
	rows, err := r.transactions.Query(ctx, `select id,coalesce(order_id,''),kind,payload,coalesce(original_job_id,''),printer_address,created_by,created_at,
		coalesce((select state from print_attempts a where a.job_id=j.id order by recorded_at desc, id desc limit 1),'pending')
		from print_jobs j where order_id=$1 order by created_at, id`, orderID)
	if err != nil {
		return nil, err
	}
	jobs := make([]domain.PrintJob, 0, 4)
	for rows.Next() {
		var j domain.PrintJob
		if err := rows.Scan(&j.ID, &j.OrderID, &j.Kind, &j.Payload, &j.OriginalJobID, &j.PrinterAddress, &j.CreatedBy, &j.CreatedAt, &j.Status); err != nil {
			rows.Close()
			return nil, err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range jobs {
		attempts, err := r.transactions.Query(ctx, `select id,job_id,state,error,reason,recipient,actor_id,occurred_at from print_attempts where job_id=$1 order by recorded_at, id`, jobs[i].ID)
		if err != nil {
			return nil, err
		}
		for attempts.Next() {
			var a domain.PrintAttempt
			if err := attempts.Scan(&a.ID, &a.JobID, &a.State, &a.Error, &a.Reason, &a.Recipient, &a.ActorID, &a.OccurredAt); err != nil {
				attempts.Close()
				return nil, err
			}
			jobs[i].Attempts = append(jobs[i].Attempts, a)
		}
		attempts.Close()
	}
	return jobs, nil
}

var _ application.PrintRepository = (*PrintRepository)(nil)
