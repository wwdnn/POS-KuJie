package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type CashRepository struct {
	transactions *TransactionRunner
}

func NewCashRepository(transactions *TransactionRunner) *CashRepository {
	return &CashRepository{transactions: transactions}
}

func (r *CashRepository) LockAccount(ctx context.Context, id string) (*domain.CashAccount, error) {
	account := &domain.CashAccount{ID: id}
	if err := r.transactions.QueryRow(ctx, `select name,version from cash_accounts where id=$1 and active=true for update`, id).Scan(&account.Name, &account.Version); err != nil {
		return account, err
	}
	err := r.transactions.QueryRow(ctx, `select coalesce(sum(case when direction='in' then amount_rp when direction='out' then -amount_rp else amount_rp end),0) from cash_ledger_entries where cash_account_id=$1`, id).Scan(&account.BalanceRp)
	return account, err
}

func (r *CashRepository) SaveMovement(ctx context.Context, movement domain.CashMovement) error {
	// RefID points at whichever row caused the movement. Routing it to the
	// matching column keeps the UNIQUE constraints meaningful: one payment can
	// only ever move the drawer once, likewise one refund disbursement.
	paymentID, refundID, transferID := "", "", ""
	switch movement.Kind {
	case "payment_cash":
		paymentID = movement.RefID
	case "refund_cash":
		refundID = movement.RefID
	case "transfer":
		transferID = movement.RefID
	}
	_, err := r.transactions.Exec(ctx, `insert into cash_ledger_entries
		(id,cash_account_id,operational_session_id,payment_id,refund_disbursement_id,transfer_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at)
		values($1,$2,nullif($3,''),nullif($4,''),nullif($5,''),nullif($6,''),$7,$8,$9,$10,$11,$12,$13)`,
		movement.ID, movement.AccountID, movement.SessionID, paymentID, refundID, transferID,
		movement.Direction, movement.AmountRp, movement.Kind, movement.Reason, movement.RecordedBy, movement.Role, movement.OccurredAt)
	return err
}

const movementColumns = `id,cash_account_id,coalesce(operational_session_id,''),direction,amount_rp,kind,reason,
	coalesce(payment_id,refund_disbursement_id,transfer_id,''),actor_id,actor_role,occurred_at`

func (r *CashRepository) scanMovements(ctx context.Context, query string, args ...any) ([]domain.CashMovement, error) {
	rows, err := r.transactions.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	movements := make([]domain.CashMovement, 0, 16)
	for rows.Next() {
		var movement domain.CashMovement
		if err := rows.Scan(&movement.ID, &movement.AccountID, &movement.SessionID, &movement.Direction,
			&movement.AmountRp, &movement.Kind, &movement.Reason, &movement.RefID,
			&movement.RecordedBy, &movement.Role, &movement.OccurredAt); err != nil {
			return nil, err
		}
		movement.CreatedAt = movement.OccurredAt
		movements = append(movements, movement)
	}
	return movements, rows.Err()
}

// Accounts reports balances derived from the ledger rather than a stored
// column, so a balance can never drift away from the entries that explain it.
func (r *CashRepository) Accounts(ctx context.Context) ([]domain.CashAccount, error) {
	rows, err := r.transactions.Query(ctx, `select a.id, a.name, a.kind, a.version,
		coalesce((select sum(case when e.direction='out' then -e.amount_rp else e.amount_rp end)
			from cash_ledger_entries e where e.cash_account_id=a.id),0)
		from cash_accounts a where a.active=true order by a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	accounts := make([]domain.CashAccount, 0, 4)
	for rows.Next() {
		var account domain.CashAccount
		if err := rows.Scan(&account.ID, &account.Name, &account.Kind, &account.Version, &account.BalanceRp); err != nil {
			return nil, err
		}
		accounts = append(accounts, account)
	}
	return accounts, rows.Err()
}

func (r *CashRepository) Movements(ctx context.Context, accountID string, after *application.Cursor, limit int) ([]domain.CashMovement, error) {
	query := `select ` + movementColumns + ` from cash_ledger_entries where ($1='' or cash_account_id=$1)`
	args := []any{accountID, limit}
	if after != nil {
		query += ` and (occurred_at, id) < ($3, $4)`
		args = append(args, after.At, after.ID)
	}
	return r.scanMovements(ctx, query+` order by occurred_at desc, id desc limit $2`, args...)
}

func (r *CashRepository) MovementsForSession(ctx context.Context, sessionID string) ([]domain.CashMovement, error) {
	return r.scanMovements(ctx, `select `+movementColumns+` from cash_ledger_entries
		where operational_session_id=$1 order by occurred_at, id`, sessionID)
}

func (r *CashRepository) SaveTransfer(ctx context.Context, transfer domain.CashTransfer) error {
	_, err := r.transactions.Exec(ctx, `insert into cash_transfers(id,source_account_id,destination_account_id,amount_rp,reason,actor_id,actor_role,created_at)
		values($1,$2,$3,$4,$5,$6,$7,$8)`, transfer.ID, transfer.SourceID, transfer.DestID, transfer.AmountRp, transfer.Reason, transfer.RecordedBy, transfer.Role, transfer.CreatedAt)
	return err
}

func (r *CashRepository) TransferByID(ctx context.Context, id string) (*domain.CashTransfer, error) {
	var t domain.CashTransfer
	err := r.transactions.QueryRow(ctx, `select id,source_account_id,destination_account_id,amount_rp,reason,actor_id,actor_role,created_at
		from cash_transfers where id=$1`, id).Scan(&t.ID, &t.SourceID, &t.DestID, &t.AmountRp, &t.Reason, &t.RecordedBy, &t.Role, &t.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &t, err
}

func (r *CashRepository) SaveCount(ctx context.Context, count domain.CashCount, countType, actorRole string) error {
	_, err := r.transactions.Exec(ctx, `insert into cash_counts
		(id,cash_account_id,operational_session_id,amount_rp,expected_amount_rp,difference_rp,count_type,reason,actor_id,actor_role,counted_at)
		values($1,$2,nullif($3,''),$4,$5,$6,$7,$8,$9,$10,$11)`, count.ID, count.AccountID, count.SessionID, count.PhysicalRp, count.ExpectedRp, count.DifferenceRp, countType, count.Reason, count.CountedBy, actorRole, count.CreatedAt)
	return err
}
