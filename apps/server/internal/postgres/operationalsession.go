package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type OperationalSessionRepository struct {
	transactions *TransactionRunner
}

func NewOperationalSessionRepository(transactions *TransactionRunner) *OperationalSessionRepository {
	return &OperationalSessionRepository{transactions: transactions}
}

const sessionColumns = `id,status,cash_account_id,physical_amount_rp,difference_reason,opened_at,version`

func (r *OperationalSessionRepository) LockPublication(ctx context.Context) error {
	return r.transactions.QueryRow(ctx, `select position from publication_state where id=true for update`).Scan(new(int64))
}

func (r *OperationalSessionRepository) OpenSession(ctx context.Context) (*domain.OperationalSession, error) {
	return r.one(ctx, `select `+sessionColumns+` from operational_sessions where status <> 'closed'`)
}

func (r *OperationalSessionRepository) SessionByID(ctx context.Context, id string) (*domain.OperationalSession, error) {
	return r.one(ctx, `select `+sessionColumns+` from operational_sessions where id=$1 for update`, id)
}

func (r *OperationalSessionRepository) one(ctx context.Context, sql string, args ...any) (*domain.OperationalSession, error) {
	var session domain.OperationalSession
	err := r.transactions.QueryRow(ctx, sql, args...).Scan(&session.ID, &session.Status, &session.CashAccountID,
		&session.PhysicalAmountRp, &session.DifferenceReason, &session.OpenedAt, &session.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &session, nil
}

func (r *OperationalSessionRepository) UnsettledCount(ctx context.Context, sessionID string) (n int, err error) {
	err = r.transactions.QueryRow(ctx, `select count(*) from orders where operational_session_id=$1
		and (order_status in ('awaiting_verification','awaiting_kitchen') or (order_status='awaiting_payment' and (checkout_deadline_at is null or checkout_deadline_at>=now()))
			or (order_status in ('queued','reserve_paid') and payment_status='partial'))`, sessionID).Scan(&n)
	return n, err
}

func (r *OperationalSessionRepository) HasFinalCount(ctx context.Context, sessionID, countID string) (ok bool, err error) {
	err = r.transactions.QueryRow(ctx, `select exists(select 1 from cash_counts c join operational_sessions s on s.id=c.operational_session_id
		where c.id=$2 and s.id=$1 and c.cash_account_id=s.cash_account_id)`, sessionID, countID).Scan(&ok)
	return ok, err
}

func (r *OperationalSessionRepository) SaveSession(ctx context.Context, session domain.OperationalSession) error {
	_, err := r.transactions.Exec(ctx, `insert into operational_sessions
		(id,status,cash_account_id,physical_amount_rp,difference_reason,opened_at,version)
		values($1,$2,$3,$4,$5,$6,$7)`,
		session.ID, string(session.Status), session.CashAccountID, session.PhysicalAmountRp,
		session.DifferenceReason, session.OpenedAt, session.Version)
	return err
}

// UpdateSessionStatus carries the expected version in the WHERE clause so two
// tablets ending the shift at once cannot both believe they did it.
func (r *OperationalSessionRepository) UpdateSessionStatus(ctx context.Context, id string, status domain.SessionStatus, expectedVersion int64, at time.Time) (domain.OperationalSession, error) {
	var closedAt *time.Time
	if status == domain.Closed {
		closedAt = &at
	}
	var session domain.OperationalSession
	err := r.transactions.QueryRow(ctx, `update operational_sessions
		set status=$1, closed_at=$2, version=version+1
		where id=$3 and version=$4
		returning `+sessionColumns, string(status), closedAt, id, expectedVersion).Scan(
		&session.ID, &session.Status, &session.CashAccountID, &session.PhysicalAmountRp,
		&session.DifferenceReason, &session.OpenedAt, &session.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.OperationalSession{}, application.ErrInvalidSession
	}
	return session, err
}

func (r *OperationalSessionRepository) SaveOpeningMovement(ctx context.Context, movement domain.CashMovement) error {
	_, err := r.transactions.Exec(ctx, `insert into cash_ledger_entries
		(id,cash_account_id,operational_session_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at)
		values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		movement.ID, movement.AccountID, movement.SessionID, movement.Direction, movement.AmountRp,
		movement.Kind, movement.Reason, movement.RecordedBy, movement.Role, movement.OccurredAt)
	return err
}

var _ application.OperationalSessionRepository = (*OperationalSessionRepository)(nil)

type SyncRepository struct {
	transactions *TransactionRunner
}

func NewSyncRepository(transactions *TransactionRunner) *SyncRepository {
	return &SyncRepository{transactions: transactions}
}

func (r *SyncRepository) Epoch(ctx context.Context) (string, error) {
	var epoch string
	err := r.transactions.QueryRow(ctx, `select epoch from publication_state where id=true`).Scan(&epoch)
	return epoch, err
}

func (r *SyncRepository) Position(ctx context.Context) (int64, error) {
	var position int64
	err := r.transactions.QueryRow(ctx, `select position from publication_state where id=true`).Scan(&position)
	return position, err
}

func (r *SyncRepository) ChangesSince(ctx context.Context, position int64, limit int) ([]application.Change, error) {
	rows, err := r.transactions.Query(ctx, `select position,entity_type,entity_id,operation,payload
		from change_log where position > $1 order by position limit $2`, position, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	changes := make([]application.Change, 0, limit)
	for rows.Next() {
		var change application.Change
		if err := rows.Scan(&change.Position, &change.EntityType, &change.EntityID, &change.Operation, &change.Payload); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}
	return changes, rows.Err()
}

var _ application.SyncRepository = (*SyncRepository)(nil)

func (r *OperationalSessionRepository) ListSessions(ctx context.Context, after *application.Cursor, limit int) ([]application.SessionSummary, error) {
	query := `select ` + sessionColumns + `,closed_at,coalesce(opened_by,''),coalesce(closed_by,'') from operational_sessions`
	args := []any{limit}
	if after != nil {
		query += ` where (opened_at, id) < ($2, $3)`
		args = append(args, after.At, after.ID)
	}
	rows, err := r.transactions.Query(ctx, query+` order by opened_at desc, id desc limit $1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]application.SessionSummary, 0, limit)
	for rows.Next() {
		var s application.SessionSummary
		if err := rows.Scan(&s.ID, &s.Status, &s.CashAccountID, &s.PhysicalAmountRp, &s.DifferenceReason, &s.OpenedAt, &s.Version, &s.ClosedAt, &s.OpenedBy, &s.ClosedBy); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// UntakenReserves lists paid reserves of a session that were never picked up
// (still reserve_paid, so the kitchen never queued them).
func (r *OperationalSessionRepository) UntakenReserves(ctx context.Context, sessionID string) ([]domain.Order, error) {
	rows, err := r.transactions.Query(ctx, `select id,code,total_rp,paid_rp,version from orders
		where operational_session_id=$1 and order_status='reserve_paid' order by code`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	orders := make([]domain.Order, 0, 4)
	for rows.Next() {
		var order domain.Order
		if err := rows.Scan(&order.ID, &order.Code, &order.TotalRp, &order.PaidRp, &order.Version); err != nil {
			return nil, err
		}
		orders = append(orders, order)
	}
	return orders, rows.Err()
}

// CancelUntakenReserve settles one untaken reserve at closing: the share the
// kitchen never made comes back as a pending refund (a reserve is never
// queued before pickup, so that is all of it), and the order is cancelled with the cashier's reason. Closing never marks the refund
// done; that stays a separate, explicit hand-over.
func (r *OperationalSessionRepository) CancelUntakenReserve(ctx context.Context, order domain.Order, reason, refundID, actorID string, at time.Time) error {
	if reason == "" || actorID == "" {
		return application.ErrInvalidSession
	}
	// ponytail: reserve_paid belum dirilis, dapur belum membuat apa pun, jadi seluruh uang kembali.
	// Bagian hangus (sudah dibuat, tak diambil) baru ada bila rilis dan pengambilan dipisah; tambahkan saat itu.
	unmadeRp := order.PaidRp
	if _, err := r.transactions.Exec(ctx, `update orders set order_status='cancelled', cancel_reason=$2, updated_at=$3, version=version+1
		where id=$1 and order_status='reserve_paid'`, order.ID, reason, at); err != nil {
		return err
	}
	if _, err := r.transactions.Exec(ctx, `insert into order_corrections(id,order_id,created_by,kind,reason,amount_rp,item_lines,created_at)
		values($1,$2,$3,'note',$4,$5,$6,$7)`,
		order.ID+"/untaken", order.ID, actorID, "reserve tidak diambil: "+reason, order.PaidRp-unmadeRp,
		fmt.Sprintf(`{"forfeited_rp":%d,"refunded_rp":%d}`, order.PaidRp-unmadeRp, unmadeRp), at); err != nil {
		return err
	}
	if unmadeRp > 0 && refundID != "" {
		if _, err := r.transactions.Exec(ctx, `insert into refunds(id,order_id,source_payment_id,status,reason,amount_rp,created_by,created_at,version)
			values($1,$2,(select id from payments where order_id=$2 order by created_at desc limit 1),'pending_return',$3,$4,$5,$6,1)`, refundID, order.ID, "reserve tidak diambil: "+reason, unmadeRp, actorID, at); err != nil {
			return err
		}
	}
	return r.transactions.publishOrder(ctx, order.ID)
}
