package repository

import (
	"database/sql"
	"errors"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

// PrintRepository: print_jobs and the append-only print_attempts. The change_log and audit
// rows come from the action envelope, so nothing is published here.
type PrintRepository struct{}

func NewPrintRepository() *PrintRepository { return &PrintRepository{} }

func (r *PrintRepository) OrderExists(tx *gorm.DB, orderID string) (ok bool, err error) {
	err = tx.Raw(`select exists(select 1 from orders where id=?)`, orderID).Row().Scan(&ok)
	return ok, err
}

const printJobCols = `id,coalesce(order_id,''),kind,payload,coalesce(original_job_id,''),printer_address,created_by,created_at`

func scanJob(row interface{ Scan(...any) error }, extra ...any) (*domain.PrintJob, error) {
	var j domain.PrintJob
	var payload []byte
	if err := row.Scan(append([]any{&j.ID, &j.OrderID, &j.Kind, &payload, &j.OriginalJobID, &j.PrinterAddress, &j.CreatedBy, &j.CreatedAt}, extra...)...); err != nil {
		return nil, err
	}
	j.Payload = payload
	return &j, nil
}

// LockJob holds the job row so two attempts for one job are decided in order.
func (r *PrintRepository) LockJob(tx *gorm.DB, id string) (*domain.PrintJob, error) {
	j, err := scanJob(tx.Raw(`select `+printJobCols+` from print_jobs where id=? for update`, id).Row()) // Raw: FOR UPDATE with coalesce
	if errors.Is(err, sql.ErrNoRows) {
		return nil, model.ErrPrintJobNotFound
	}
	return j, err
}

func (r *PrintRepository) SaveJob(tx *gorm.DB, j domain.PrintJob) error {
	return tx.Exec(`insert into print_jobs(id,order_id,kind,payload,original_job_id,printer_address,created_by)
		values(?,nullif(?,''),?,?::jsonb,nullif(?,''),?,?)`,
		j.ID, j.OrderID, j.Kind, string(j.Payload), j.OriginalJobID, j.PrinterAddress, j.CreatedBy).Error
}

func (r *PrintRepository) Attempt(tx *gorm.DB, id string) (*domain.PrintAttempt, error) {
	var a domain.PrintAttempt
	err := tx.Raw(`select id,job_id,state,error,reason,recipient,actor_id,occurred_at from print_attempts where id=?`, id).Row().
		Scan(&a.ID, &a.JobID, &a.State, &a.Error, &a.Reason, &a.Recipient, &a.ActorID, &a.OccurredAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &a, err
}

func (r *PrintRepository) LatestState(tx *gorm.DB, jobID string) (state string, err error) {
	err = tx.Raw(`select coalesce((select state from print_attempts where job_id=? order by recorded_at desc, id desc limit 1),'pending')`, jobID).Row().Scan(&state)
	return state, err
}

// recorded_at uses clock_timestamp(): now() is the transaction start, so an attempt that
// waited on the job lock could sort before one that committed first.
func (r *PrintRepository) SaveAttempt(tx *gorm.DB, a domain.PrintAttempt) error {
	return tx.Exec(`insert into print_attempts(id,job_id,state,error,reason,recipient,actor_id,occurred_at,recorded_at) values(?,?,?,?,?,?,?,?,clock_timestamp())`,
		a.ID, a.JobID, a.State, a.Error, a.Reason, a.Recipient, a.ActorID, a.OccurredAt).Error
}

func (r *PrintRepository) JobsForOrder(tx *gorm.DB, orderID string) ([]domain.PrintJob, error) {
	rows, err := tx.Raw(`select `+printJobCols+`,
		coalesce((select state from print_attempts a where a.job_id=j.id order by recorded_at desc, id desc limit 1),'pending')
		from print_jobs j where order_id=? order by created_at, id`, orderID).Rows()
	if err != nil {
		return nil, err
	}
	jobs := make([]domain.PrintJob, 0, 4)
	idx := map[string]int{}
	for rows.Next() {
		var status string
		j, err := scanJob(rows, &status)
		if err != nil {
			rows.Close()
			return nil, err
		}
		j.Status = status
		idx[j.ID] = len(jobs)
		jobs = append(jobs, *j)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(jobs) == 0 {
		return jobs, err
	}
	at, err := tx.Raw(`select id,job_id,state,error,reason,recipient,actor_id,occurred_at from print_attempts
		where job_id in (select id from print_jobs where order_id=?) order by recorded_at, id`, orderID).Rows()
	if err != nil {
		return nil, err
	}
	defer at.Close()
	for at.Next() {
		var a domain.PrintAttempt
		if err := at.Scan(&a.ID, &a.JobID, &a.State, &a.Error, &a.Reason, &a.Recipient, &a.ActorID, &a.OccurredAt); err != nil {
			return nil, err
		}
		i := idx[a.JobID]
		jobs[i].Attempts = append(jobs[i].Attempts, a)
	}
	return jobs, at.Err()
}
