package postgres

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/telemetry"
)

// ReadStats is one round trip: waiting outbox jobs, age of the oldest, feed position.
func ReadStats(ctx context.Context, pool *pgxpool.Pool) (telemetry.Stats, error) {
	var st telemetry.Stats
	err := pool.QueryRow(ctx, `select
		(select count(*) from outbox_jobs where status in ('pending','retry')),
		coalesce((select extract(epoch from now()-min(available_at)) from outbox_jobs where status in ('pending','retry') and available_at<=now()),0),
		(select position from publication_state)`).Scan(&st.OutboxPending, &st.OutboxOldest, &st.SyncPosition)
	return st, err
}
