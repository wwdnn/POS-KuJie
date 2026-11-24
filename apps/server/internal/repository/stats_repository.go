package repository

import (
	"github.com/thekujie/server/internal/telemetry"
	"gorm.io/gorm"
)

type StatsRepository struct{}

func NewStatsRepository() *StatsRepository { return &StatsRepository{} }

// Read is one round trip: waiting outbox jobs, age of the oldest due one, feed position.
func (r *StatsRepository) Read(tx *gorm.DB) (telemetry.Stats, error) {
	var st telemetry.Stats
	// Raw: three scalar subqueries in one select; the builder has no form for that.
	err := tx.Raw(`select
		(select count(*) from outbox_jobs where status in ('pending','retry')),
		coalesce((select extract(epoch from now()-min(available_at)) from outbox_jobs where status in ('pending','retry') and available_at<=now()),0),
		(select position from publication_state)`).Row().Scan(&st.OutboxPending, &st.OutboxOldest, &st.SyncPosition)
	return st, err
}
