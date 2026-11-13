package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
)

type QuarantineRepository struct{ transactions *TransactionRunner }

func NewQuarantineRepository(t *TransactionRunner) *QuarantineRepository {
	return &QuarantineRepository{t}
}

const quarantineCols = `action_id,action_type,actor_id,occurred_at,received_at,payload,reason,status,coalesce(resolved_by,''),resolved_at,resolution_note`

func (r *QuarantineRepository) Save(ctx context.Context, q application.QuarantinedAction) error {
	_, err := r.transactions.Exec(ctx, `insert into sync_quarantine(action_id,action_type,actor_id,occurred_at,received_at,payload,reason)
		values($1,$2,$3,$4,$5,$6,$7) on conflict(action_id) do nothing`,
		q.ActionID, q.ActionType, q.ActorID, q.OccurredAt, q.ReceivedAt, []byte(q.Payload), q.Reason)
	return err
}

func scanQuarantine(row pgx.Row) (q application.QuarantinedAction, err error) {
	var payload []byte
	err = row.Scan(&q.ActionID, &q.ActionType, &q.ActorID, &q.OccurredAt, &q.ReceivedAt, &payload, &q.Reason, &q.Status, &q.ResolvedBy, &q.ResolvedAt, &q.ResolutionNote)
	q.Payload = payload
	return
}

// List uses sync_quarantine_status_idx (status, received_at, action_id): keyset paging, no offset.
func (r *QuarantineRepository) List(ctx context.Context, status string, after *application.Cursor, limit int) ([]application.QuarantinedAction, error) {
	q, args := `select `+quarantineCols+` from sync_quarantine where status=$1`, []any{status, limit}
	if after != nil {
		q += ` and (received_at,action_id) > ($3,$4)`
		args = append(args, after.At, after.ID)
	}
	rows, err := r.transactions.Query(ctx, q+` order by received_at,action_id limit $2`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []application.QuarantinedAction{}
	for rows.Next() {
		item, err := scanQuarantine(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (r *QuarantineRepository) Resolve(ctx context.Context, id, status, by, note string, at time.Time) (application.QuarantinedAction, error) {
	q, err := scanQuarantine(r.transactions.QueryRow(ctx, `update sync_quarantine set status=$2,resolved_by=$3,resolved_at=$5,resolution_note=$4
		where action_id=$1 and status='quarantined' returning `+quarantineCols, id, status, by, note, at))
	if errors.Is(err, pgx.ErrNoRows) {
		cur, err2 := scanQuarantine(r.transactions.QueryRow(ctx, `select `+quarantineCols+` from sync_quarantine where action_id=$1`, id))
		switch {
		case errors.Is(err2, pgx.ErrNoRows):
			return q, application.ErrQuarantineNotFound
		case err2 != nil:
			return q, err2
		case cur.Status == status && cur.ResolvedBy == by: // same admin repeating the decision
			return cur, nil
		}
		return q, application.ErrQuarantineResolved
	}
	return q, err
}

var _ application.QuarantineRepository = (*QuarantineRepository)(nil)
