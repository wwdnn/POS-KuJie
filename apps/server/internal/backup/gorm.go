package backup

import (
	"context"
	"fmt"

	"gorm.io/gorm"
)

// TakeSnapshotDB is TakeSnapshot over GORM (cmd/ops). Same tables, same totals.
func TakeSnapshotDB(ctx context.Context, db *gorm.DB) (Snapshot, error) {
	db = db.WithContext(ctx)
	s := Snapshot{Counts: map[string]int64{}}
	for _, table := range counted {
		var n int64
		if err := db.Table(table).Count(&n).Error; err != nil {
			return s, fmt.Errorf("%s: %w", table, err)
		}
		s.Counts[table] = n
	}
	// Raw: one round trip of scalar subqueries; the builder cannot express it.
	err := db.Raw(`select
		coalesce((select sum(amount_rp) from payments),0),
		coalesce((select sum(amount_rp) from refunds),0),
		coalesce((select sum(amount_rp) from cash_ledger_entries where direction='in'),0),
		coalesce((select sum(amount_rp) from cash_ledger_entries where direction='out'),0),
		coalesce((select max(version) from schema_migrations),0),
		(select count(*) from information_schema.tables where table_schema='public')`).
		Row().Scan(&s.PaymentsRp, &s.RefundsRp, &s.LedgerInRp, &s.LedgerOutRp, &s.SchemaVersion, &s.Tables)
	return s, err
}

// RearmDB is Rearm over GORM: new sync epoch, in-flight outbox jobs back to pending.
func RearmDB(ctx context.Context, db *gorm.DB) (newEpoch string, err error) {
	tx := db.WithContext(ctx).Begin()
	defer tx.Rollback()
	// Raw: gen_random_uuid() with RETURNING on the single-row table.
	if err = tx.Raw(`update publication_state set epoch=gen_random_uuid()::text returning epoch`).Row().Scan(&newEpoch); err != nil {
		return "", err
	}
	if err = tx.Table("outbox_jobs").Where("status = 'running'").
		Updates(map[string]any{"status": "pending", "locked_at": nil, "locked_by": nil}).Error; err != nil {
		return "", err
	}
	return newEpoch, tx.Commit().Error
}
