package repository

import (
	"time"

	"github.com/thekujie/server/internal/entity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type OutboxRepository struct{}

func NewOutboxRepository() *OutboxRepository { return &OutboxRepository{} }

// Enqueue is idempotent by job id and joins the caller's transaction.
func (r *OutboxRepository) Enqueue(tx *gorm.DB, job *entity.OutboxJob) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(job).Error
}

// Claim leases due jobs with SKIP LOCKED so concurrent workers never take the same row, and takes
// over jobs whose worker died (lease expired). attempts is counted at claim, so a job that crashes
// its worker still runs out of tries.
func (r *OutboxRepository) Claim(tx *gorm.DB, workerID string, limit int, lease time.Duration) ([]entity.OutboxJob, error) {
	due := tx.Session(&gorm.Session{NewDB: true}).Model(&entity.OutboxJob{}).Select("id").
		// make_interval has no builder form.
		Where("(status in ? and available_at <= now()) or (status = 'running' and locked_at < now() - make_interval(secs => ?))",
			[]string{"pending", "retry"}, lease.Seconds()).
		Order("available_at, id").Limit(limit).
		Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
	var jobs []entity.OutboxJob
	err := tx.Model(&jobs).Clauses(clause.Returning{}).Where("id in (?)", due).Updates(map[string]any{
		"status": "running", "attempts": gorm.Expr("attempts + 1"), "locked_at": gorm.Expr("now()"), "locked_by": workerID,
	}).Error
	return jobs, err
}

func (r *OutboxRepository) Complete(tx *gorm.DB, jobID, workerID string) error {
	return r.finish(tx, jobID, workerID, map[string]any{"status": "done", "completed_at": gorm.Expr("now()"), "last_error": ""})
}

func (r *OutboxRepository) Retry(tx *gorm.DB, jobID, workerID, reason string, at time.Time) error {
	return r.finish(tx, jobID, workerID, map[string]any{"status": "retry", "available_at": at, "last_error": reason})
}

func (r *OutboxRepository) Bury(tx *gorm.DB, jobID, workerID, reason string) error {
	return r.finish(tx, jobID, workerID, map[string]any{"status": "dead", "last_error": reason})
}

// finish is a no-op when the lease was lost: the job already belongs to another worker, and every
// effect is idempotent by job id.
func (r *OutboxRepository) finish(tx *gorm.DB, jobID, workerID string, set map[string]any) error {
	set["locked_at"], set["locked_by"] = nil, nil
	return tx.Model(&entity.OutboxJob{}).Where("id = ? and locked_by = ? and status = 'running'", jobID, workerID).Updates(set).Error
}
