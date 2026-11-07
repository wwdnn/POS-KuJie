package postgres

import (
	"context"
	"testing"
)

func TestReadStatsCountsWaitingJobsAndFeedPosition(t *testing.T) {
	_, pool := openTransactionTest(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `delete from outbox_jobs`); err != nil {
		t.Fatal(err)
	}
	defer pool.Exec(ctx, `delete from outbox_jobs`)
	if _, err := pool.Exec(ctx, `insert into outbox_jobs(id,kind,payload,status,available_at) values
		('s1','telegram','{}','pending',now()-interval '10 minutes'),
		('s2','telegram','{}','retry',now()-interval '1 minute'),
		('s3','telegram','{}','done',now()-interval '1 hour'),
		('s4','telegram','{}','pending',now()+interval '1 hour')`); err != nil {
		t.Fatal(err)
	}
	st, err := ReadStats(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	// s4 is waiting but not due yet, so it counts as pending and never as age.
	if st.OutboxPending != 3 || st.OutboxOldest < 590 || st.OutboxOldest > 700 {
		t.Fatalf("stats = %+v", st)
	}
}
