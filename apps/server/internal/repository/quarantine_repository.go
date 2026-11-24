package repository

import (
	"database/sql"
	"errors"
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

// QuarantineRepository: sync_quarantine. Every method runs in the caller's transaction.
type QuarantineRepository struct{}

func NewQuarantineRepository() *QuarantineRepository { return &QuarantineRepository{} }

const quarantineCols = `action_id,action_type,actor_id,occurred_at,received_at,payload,reason,status,coalesce(resolved_by,''),resolved_at,resolution_note`

func scanQuarantine(row interface{ Scan(...any) error }) (q domain.QuarantinedAction, err error) {
	var payload []byte
	err = row.Scan(&q.ActionID, &q.ActionType, &q.ActorID, &q.OccurredAt, &q.ReceivedAt, &payload, &q.Reason, &q.Status, &q.ResolvedBy, &q.ResolvedAt, &q.ResolutionNote)
	q.Payload = payload
	return
}

// Save is idempotent on action_id: a phone resending the batch changes nothing.
func (r *QuarantineRepository) Save(tx *gorm.DB, q domain.QuarantinedAction) error {
	return tx.Exec(`insert into sync_quarantine(action_id,action_type,actor_id,occurred_at,received_at,payload,reason)
		values(?,?,?,?,?,?::jsonb,?) on conflict(action_id) do nothing`,
		q.ActionID, q.ActionType, q.ActorID, q.OccurredAt, q.ReceivedAt, string(q.Payload), q.Reason).Error
}

// List uses sync_quarantine_status_idx (status, received_at, action_id): keyset paging, no offset.
func (r *QuarantineRepository) List(tx *gorm.DB, status string, after *model.Cursor, limit int) ([]domain.QuarantinedAction, error) {
	q, args := `select `+quarantineCols+` from sync_quarantine where status=?`, []any{status}
	if after != nil {
		q += ` and (received_at,action_id) > (?,?)`
		args = append(args, after.At, after.ID)
	}
	rows, err := tx.Raw(q+` order by received_at,action_id limit ?`, append(args, limit)...).Rows() // Raw: row-value keyset comparison
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []domain.QuarantinedAction{}
	for rows.Next() {
		item, err := scanQuarantine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// Resolve returns the row after the update; ErrQuarantineNotFound / ErrQuarantineResolved otherwise.
func (r *QuarantineRepository) Resolve(tx *gorm.DB, id, status, by, note string, at time.Time) (domain.QuarantinedAction, error) {
	q, err := scanQuarantine(tx.Raw(`update sync_quarantine set status=?,resolved_by=?,resolved_at=?,resolution_note=?
		where action_id=? and status='quarantined' returning `+quarantineCols, status, by, at, note, id).Row())
	if !errors.Is(err, sql.ErrNoRows) {
		return q, err
	}
	cur, err := scanQuarantine(tx.Raw(`select `+quarantineCols+` from sync_quarantine where action_id=?`, id).Row())
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return q, model.ErrQuarantineNotFound
	case err != nil:
		return q, err
	case cur.Status == status && cur.ResolvedBy == by: // same admin repeating the decision
		return cur, nil
	}
	return q, model.ErrQuarantineResolved
}
