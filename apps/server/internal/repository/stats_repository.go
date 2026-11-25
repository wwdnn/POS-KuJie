package repository

import (
	"github.com/thekujie/server/internal/telemetry"
	"gorm.io/gorm"
)

type StatsRepository struct{}

func NewStatsRepository() *StatsRepository { return &StatsRepository{} }

func (r *StatsRepository) Read(tx *gorm.DB) (telemetry.Stats, error) {
	var st telemetry.Stats

	// Raw: three scalar subqueries in one select.
	err := tx.Raw(`select
		(select count(*) from outbox_jobs where status in ('pending','retry')),
		coalesce((select extract(epoch from now()-min(available_at)) from outbox_jobs where status in ('pending','retry') and available_at<=now()),0),
		(select position from publication_state)`).Row().Scan(&st.OutboxPending, &st.OutboxOldest, &st.SyncPosition)

	return st, err
}
