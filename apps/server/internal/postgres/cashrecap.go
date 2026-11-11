package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func (r *CashRepository) CreateAccount(ctx context.Context, a domain.CashAccount) error {
	_, err := r.transactions.Exec(ctx, `insert into cash_accounts(id,name,kind,version) values($1,$2,$3,$4)`, a.ID, a.Name, a.Kind, a.Version)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return application.ErrAccountExists
	}
	return err
}

// Recap runs three grouped queries over the period indexes (cash_ledger_period_idx,
// cash_ledger_session_idx, cash_counts_period_idx); work grows with rows in the
// range, not with accounts x rows.
// ponytail: opening balance before From sums all earlier ledger rows; add a
// daily balance snapshot table if the ledger passes ~1M rows.
func (r *CashRepository) Recap(ctx context.Context, f application.RecapFilter) ([]application.AccountRecap, error) {
	rows, err := r.transactions.Query(ctx, `select id,name,kind from cash_accounts where active order by id`)
	if err != nil {
		return nil, err
	}
	result := []application.AccountRecap{}
	index := map[string]int{}
	for rows.Next() {
		var a application.AccountRecap
		if err := rows.Scan(&a.AccountID, &a.Name, &a.Kind); err != nil {
			rows.Close()
			return nil, err
		}
		index[a.AccountID] = len(result)
		result = append(result, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	session := f.SessionID != ""
	if !session {
		rows, err = r.transactions.Query(ctx, `select cash_account_id, sum(case when direction='out' then -amount_rp else amount_rp end)
			from cash_ledger_entries where occurred_at < $1 group by 1`, f.From)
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
	rangeSQL, args := `occurred_at >= $1 and occurred_at < $2`, []any{f.From, f.To}
	if session {
		rangeSQL, args = `operational_session_id = $1`, []any{f.SessionID}
	}
	rows, err = r.transactions.Query(ctx, `select cash_account_id, direction, kind='opening', sum(amount_rp), count(*)
		from cash_ledger_entries where `+rangeSQL+` group by 1,2,3`, args...)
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
	countRange := `counted_at >= $1 and counted_at < $2`
	if session {
		countRange = `operational_session_id = $1`
	}
	rows, err = r.transactions.Query(ctx, `select cash_account_id, sum(difference_rp), count(*),
		(array_agg(amount_rp order by counted_at desc, id desc))[1]
		from cash_counts where `+countRange+` group by 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var diff int64
		var n int
		var counted int64
		if err := rows.Scan(&id, &diff, &n, &counted); err != nil {
			return nil, err
		}
		if i, ok := index[id]; ok {
			result[i].DifferenceRp, result[i].CountCount, result[i].CountedRp = diff, n, &counted
		}
	}
	return result, rows.Err()
}
