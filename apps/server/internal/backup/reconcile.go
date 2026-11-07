package backup

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Snapshot is what reconciliation compares: row counts, money totals, schema.
type Snapshot struct {
	Counts        map[string]int64 `json:"counts"`
	PaymentsRp    int64            `json:"payments_rp"`
	RefundsRp     int64            `json:"refunds_rp"`
	LedgerInRp    int64            `json:"ledger_in_rp"`
	LedgerOutRp   int64            `json:"ledger_out_rp"`
	SchemaVersion int64            `json:"schema_version"`
	Tables        int64            `json:"tables"`
}

// Counted tables are the ones whose loss would cost money or history.
var counted = []string{"orders", "payments", "refunds", "refund_disbursements", "cash_ledger_entries", "cash_counts", "operational_sessions", "staff_users", "change_log", "outbox_jobs"}

func TakeSnapshot(ctx context.Context, pool *pgxpool.Pool) (Snapshot, error) {
	s := Snapshot{Counts: map[string]int64{}}
	for _, table := range counted {
		var n int64
		if err := pool.QueryRow(ctx, "select count(*) from "+table).Scan(&n); err != nil {
			return s, fmt.Errorf("%s: %w", table, err)
		}
		s.Counts[table] = n
	}
	err := pool.QueryRow(ctx, `select
		coalesce((select sum(amount_rp) from payments),0),
		coalesce((select sum(amount_rp) from refunds),0),
		coalesce((select sum(amount_rp) from cash_ledger_entries where direction='in'),0),
		coalesce((select sum(amount_rp) from cash_ledger_entries where direction='out'),0),
		coalesce((select max(version) from schema_migrations),0),
		(select count(*) from information_schema.tables where table_schema='public')`).
		Scan(&s.PaymentsRp, &s.RefundsRp, &s.LedgerInRp, &s.LedgerOutRp, &s.SchemaVersion, &s.Tables)
	return s, err
}

// Diff lists every difference; empty means the restore is faithful.
func Diff(source, restored Snapshot) []string {
	var d []string
	for _, table := range counted {
		if source.Counts[table] != restored.Counts[table] {
			d = append(d, fmt.Sprintf("%s: %d != %d", table, source.Counts[table], restored.Counts[table]))
		}
	}
	for _, c := range []struct {
		name string
		a, b int64
	}{
		{"payments_rp", source.PaymentsRp, restored.PaymentsRp},
		{"refunds_rp", source.RefundsRp, restored.RefundsRp},
		{"ledger_in_rp", source.LedgerInRp, restored.LedgerInRp},
		{"ledger_out_rp", source.LedgerOutRp, restored.LedgerOutRp},
		{"schema_version", source.SchemaVersion, restored.SchemaVersion},
		{"tables", source.Tables, restored.Tables},
	} {
		if c.a != c.b {
			d = append(d, fmt.Sprintf("%s: %d != %d", c.name, c.a, c.b))
		}
	}
	return d
}
