package repository

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

// CashRepository: the cash ledger, transfers, counts and recap. Every method runs in the caller's transaction.
type CashRepository struct{}

func NewCashRepository() *CashRepository { return &CashRepository{} }

// LockAccount locks the account row and reads its balance.
func (r *CashRepository) LockAccount(tx *gorm.DB, id string) (*entity.CashAccount, error) {
	a := &entity.CashAccount{ID: id}
	if err := tx.Raw(`select name,version from cash_accounts where id=? and active=true for update`, id).Row().Scan(&a.Name, &a.Version); err != nil {
		return a, err
	}
	err := tx.Raw(`select coalesce(sum(case when direction='in' then amount_rp when direction='out' then -amount_rp else amount_rp end),0) from cash_ledger_entries where cash_account_id=?`, id).Row().Scan(&a.BalanceRp)
	return a, err
}

// SaveMovement routes RefID to the matching column so each UNIQUE constraint keeps its meaning:
// one payment moves the drawer once, likewise one refund disbursement.
func (r *CashRepository) SaveMovement(tx *gorm.DB, m entity.CashMovement) error {
	paymentID, refundID, transferID := "", "", ""
	switch m.Kind {
	case "payment_cash":
		paymentID = m.RefID
	case "refund_cash":
		refundID = m.RefID
	case "transfer":
		transferID = m.RefID
	}
	return tx.Exec(`insert into cash_ledger_entries
		(id,cash_account_id,operational_session_id,payment_id,refund_disbursement_id,transfer_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at)
		values(?,?,nullif(?,''),nullif(?,''),nullif(?,''),nullif(?,''),?,?,?,?,?,?,?)`,
		m.ID, m.AccountID, m.SessionID, paymentID, refundID, transferID,
		m.Direction, m.AmountRp, m.Kind, m.Reason, m.RecordedBy, m.Role, m.OccurredAt).Error
}

// scanMovements: Raw because the ref_id is coalesce over three nullable foreign keys.
func (r *CashRepository) scanMovements(tx *gorm.DB, sql string, args ...any) ([]entity.CashMovement, error) {
	rows, err := tx.Raw(sql, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]entity.CashMovement, 0, 16)
	for rows.Next() {
		var m entity.CashMovement
		if err := rows.Scan(&m.ID, &m.AccountID, &m.SessionID, &m.Direction, &m.AmountRp, &m.Kind, &m.Reason, &m.RefID,
			&m.RecordedBy, &m.Role, &m.OccurredAt); err != nil {
			return nil, err
		}
		m.CreatedAt = m.OccurredAt
		out = append(out, m)
	}
	return out, rows.Err()
}

const movementColumns = `id,cash_account_id,coalesce(operational_session_id,''),direction,amount_rp,kind,reason,
	coalesce(payment_id,refund_disbursement_id,transfer_id,''),actor_id,actor_role,occurred_at`

// Accounts reports balances derived from the ledger, never a stored column.
func (r *CashRepository) Accounts(tx *gorm.DB) ([]entity.CashAccount, error) {
	// Raw: correlated sum per account.
	rows, err := tx.Raw(`select a.id, a.name, a.kind, a.version,
		coalesce((select sum(case when e.direction='out' then -e.amount_rp else e.amount_rp end)
			from cash_ledger_entries e where e.cash_account_id=a.id),0)
		from cash_accounts a where a.active=true order by a.id`).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]entity.CashAccount, 0, 4)
	for rows.Next() {
		var a entity.CashAccount
		if err := rows.Scan(&a.ID, &a.Name, &a.Kind, &a.Version, &a.BalanceRp); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Movements pages newest first on (occurred_at, id).
func (r *CashRepository) Movements(tx *gorm.DB, accountID string, after *model.Cursor, limit int) ([]entity.CashMovement, error) {
	q := `select ` + movementColumns + ` from cash_ledger_entries where (?='' or cash_account_id=?)`
	args := []any{accountID, accountID}
	if after != nil {
		q += ` and (occurred_at, id) < (?, ?)`
		args = append(args, after.At, after.ID)
	}
	return r.scanMovements(tx, q+` order by occurred_at desc, id desc limit ?`, append(args, limit)...)
}

func (r *CashRepository) MovementsForSession(tx *gorm.DB, sessionID string) ([]entity.CashMovement, error) {
	return r.scanMovements(tx, `select `+movementColumns+` from cash_ledger_entries
		where operational_session_id=? order by occurred_at, id`, sessionID)
}

func (r *CashRepository) SaveTransfer(tx *gorm.DB, t entity.CashTransfer) error {
	return tx.Exec(`insert into cash_transfers(id,source_account_id,destination_account_id,amount_rp,reason,actor_id,actor_role,created_at)
		values(?,?,?,?,?,?,?,?)`, t.ID, t.SourceID, t.DestID, t.AmountRp, t.Reason, t.RecordedBy, t.Role, t.CreatedAt).Error
}

// TransferByID answers nil when the transfer does not exist yet.
func (r *CashRepository) TransferByID(tx *gorm.DB, id string) (*entity.CashTransfer, error) {
	var t entity.CashTransfer
	rows, err := tx.Raw(`select id,source_account_id,destination_account_id,amount_rp,reason,actor_id,actor_role,created_at
		from cash_transfers where id=?`, id).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	err = rows.Scan(&t.ID, &t.SourceID, &t.DestID, &t.AmountRp, &t.Reason, &t.RecordedBy, &t.Role, &t.CreatedAt)
	return &t, err
}

func (r *CashRepository) SaveCount(tx *gorm.DB, c entity.CashCount, countType, actorRole string) error {
	return tx.Exec(`insert into cash_counts
		(id,cash_account_id,operational_session_id,amount_rp,expected_amount_rp,difference_rp,count_type,reason,actor_id,actor_role,counted_at)
		values(?,?,nullif(?,''),?,?,?,?,?,?,?,?)`, c.ID, c.AccountID, c.SessionID, c.PhysicalRp, c.ExpectedRp, c.DifferenceRp,
		countType, c.Reason, c.CountedBy, actorRole, c.CreatedAt).Error
}

func (r *CashRepository) CreateAccount(tx *gorm.DB, a entity.CashAccount) error {
	err := tx.Exec(`insert into cash_accounts(id,name,kind,version) values(?,?,?,?)`, a.ID, a.Name, a.Kind, a.Version).Error
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return model.ErrAccountExists
	}
	return err
}

// Recap runs three grouped queries over the period indexes (cash_ledger_period_idx,
// cash_ledger_session_idx, cash_counts_period_idx); work grows with rows in the range.
// ponytail: opening balance before From sums all earlier ledger rows; add a daily balance
// snapshot table if the ledger passes ~1M rows.
func (r *CashRepository) Recap(tx *gorm.DB, f model.RecapFilter) ([]model.AccountRecap, error) {
	result := []model.AccountRecap{}
	index := map[string]int{}
	if err := tx.Raw(`select id as account_id,name,kind from cash_accounts where active order by id`).Scan(&result).Error; err != nil {
		return nil, err
	}
	for i := range result {
		index[result[i].AccountID] = i
	}
	session := f.SessionID != ""
	// Raw below: grouped sums with a boolean group key and array_agg ordering.
	if !session {
		rows, err := tx.Raw(`select cash_account_id, sum(case when direction='out' then -amount_rp else amount_rp end)
			from cash_ledger_entries where occurred_at < ? group by 1`, f.From).Rows()
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var sum int64
			if err := rows.Scan(&id, &sum); err != nil {
				rows.Close()
				return nil, err
			}
			if i, ok := index[id]; ok {
				result[i].OpeningRp = sum
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	rangeSQL, args := `occurred_at >= ? and occurred_at < ?`, []any{f.From, f.To}
	if session {
		rangeSQL, args = `operational_session_id = ?`, []any{f.SessionID}
	}
	rows, err := tx.Raw(`select cash_account_id, direction, kind='opening', sum(amount_rp), count(*)
		from cash_ledger_entries where `+rangeSQL+` group by 1,2,3`, args...).Rows()
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, direction string
		var opening bool
		var sum int64
		var n int
		if err := rows.Scan(&id, &direction, &opening, &sum, &n); err != nil {
			rows.Close()
			return nil, err
		}
		i, ok := index[id]
		if !ok {
			continue
		}
		result[i].MovementCount += n
		switch {
		case opening:
			result[i].OpeningRp += sum
		case direction == "out":
			result[i].OutRp += sum
		default:
			result[i].InRp += sum
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	countRange := `counted_at >= ? and counted_at < ?`
	if session {
		countRange = `operational_session_id = ?`
	}
	rows, err = tx.Raw(`select cash_account_id, sum(difference_rp), count(*),
		(array_agg(amount_rp order by counted_at desc, id desc))[1]
		from cash_counts where `+countRange+` group by 1`, args...).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var diff, counted int64
		var n int
		if err := rows.Scan(&id, &diff, &n, &counted); err != nil {
			return nil, err
		}
		if i, ok := index[id]; ok {
			result[i].DifferenceRp, result[i].CountCount, result[i].CountedRp = diff, n, &counted
		}
	}
	return result, rows.Err()
}
