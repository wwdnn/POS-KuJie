package test

import (
	"testing"

	"github.com/thekujie/server/internal/config"
)

func TestReadStatsCountsWaitingJobsAndFeedPosition(t *testing.T) {
	newApp(t)
	exec(t, `delete from outbox_jobs`)
	t.Cleanup(func() { db.Exec(`delete from outbox_jobs`) })
	exec(t, `insert into outbox_jobs(id,kind,payload,status,available_at) values
		('s1','telegram','{}','pending',now()-interval '10 minutes'),
		('s2','telegram','{}','retry',now()-interval '1 minute'),
		('s3','telegram','{}','done',now()-interval '1 hour'),
		('s4','telegram','{}','pending',now()+interval '1 hour')`)
	st, err := config.StatsUseCase.Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if st.OutboxPending != 3 || st.OutboxOldest < 590 || st.OutboxOldest > 700 {
		t.Fatalf("stats = %+v", st)
	}
}
