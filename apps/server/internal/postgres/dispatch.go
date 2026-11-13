package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type DispatchRepository struct {
	transactions *TransactionRunner
}

func NewDispatchRepository(transactions *TransactionRunner) *DispatchRepository {
	return &DispatchRepository{transactions: transactions}
}

// LockOrder holds the order row so its status cannot change between the check
// and the dispatch insert: an order completed in that gap would otherwise get
// a ticket nobody is waiting for.
func (r *DispatchRepository) LockOrder(ctx context.Context, orderID string) (string, error) {
	var status string
	err := r.transactions.QueryRow(ctx, `select order_status from orders where id=$1 for update`, orderID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", application.ErrOrderNotFound
	}
	return status, err
}

func (r *DispatchRepository) RequirementExists(ctx context.Context, orderID, groupID string) (bool, error) {
	var exists bool
	err := r.transactions.QueryRow(ctx, `select exists(select 1 from work_requirements where order_id=$1 and work_group_id=$2)`, orderID, groupID).Scan(&exists)
	return exists, err
}

func (r *DispatchRepository) SaveDispatch(ctx context.Context, dispatch domain.WorkDispatch) error {
	_, err := r.transactions.Exec(ctx, `insert into work_dispatches(id,order_id,work_group_id,method,actor_id,dispatched_at)
		values($1,$2,$3,$4,$5,$6)`, dispatch.ID, dispatch.OrderID, dispatch.GroupID, dispatch.Method, dispatch.ActorID, dispatch.DispatchedAt)
	return err
}

func (r *DispatchRepository) DispatchesForOrder(ctx context.Context, orderID string) ([]domain.WorkDispatch, error) {
	rows, err := r.transactions.Query(ctx, `select id,order_id,work_group_id,method,actor_id,dispatched_at
		from work_dispatches where order_id=$1 order by dispatched_at, id`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	dispatches := make([]domain.WorkDispatch, 0, 4)
	for rows.Next() {
		var dispatch domain.WorkDispatch
		if err := rows.Scan(&dispatch.ID, &dispatch.OrderID, &dispatch.GroupID, &dispatch.Method, &dispatch.ActorID, &dispatch.DispatchedAt); err != nil {
			return nil, err
		}
		dispatches = append(dispatches, dispatch)
	}
	return dispatches, rows.Err()
}

func (r *DispatchRepository) PaperNumberUsed(ctx context.Context, code string) (used bool, err error) {
	err = r.transactions.QueryRow(ctx, `select exists(select 1 from emergency_notes e where upper(btrim(e.original_order_code))=upper(btrim($1))
		and coalesce(e.operational_session_id,'')=coalesce((select id from operational_sessions where status<>'closed' order by opened_at desc limit 1),''))`, code).Scan(&used)
	return
}

func (r *DispatchRepository) ExistingNote(ctx context.Context, noteID string) (*domain.EmergencyNote, error) {
	var note domain.EmergencyNote
	err := r.transactions.QueryRow(ctx, `select id,original_order_code,coalesce(match_order_id,''),items,created_by,coalesce(operational_session_id,''),created_at
		from emergency_notes where id=$1 for update`, noteID).Scan(
		&note.ID, &note.OrderCode, &note.MatchOrderID, &note.Items, &note.CreatedBy, &note.SessionID, &note.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &note, nil
}

func (r *DispatchRepository) SaveNote(ctx context.Context, note domain.EmergencyNote) error {
	_, err := r.transactions.Exec(ctx, `insert into emergency_notes(id,original_order_code,match_order_id,items,created_by,operational_session_id,created_at)
		values($1,$2,nullif($3,''),$4,$5,coalesce(nullif($6,''),(select id from operational_sessions where status<>'closed' order by opened_at desc limit 1)),$7)`,
		note.ID, note.OrderCode, note.MatchOrderID, note.Items, note.CreatedBy, note.SessionID, note.CreatedAt)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" { // emergency_notes_paper_number_uq
		return application.ErrPaperNumberUsed
	}
	return err
}

var _ application.DispatchRepository = (*DispatchRepository)(nil)
