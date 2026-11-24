package test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/thekujie/server/internal/config"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

func outboxState(t *testing.T, id string) (string, int, string) {
	t.Helper()
	var status, by string
	var attempts int
	if err := db.Raw(`select status, attempts, coalesce(locked_by,'') from outbox_jobs where id=?`, id).Row().Scan(&status, &attempts, &by); err != nil {
		t.Fatal(err)
	}
	return status, attempts, by
}

func newOutbox(t *testing.T) *usecase.OutboxUseCase {
	t.Helper()
	newApp(t) // truncates outbox_jobs, wires config.OutboxUseCase
	return config.OutboxUseCase
}

func TestOutboxEnqueueIsIdempotentAndRollsBackWithCaller(t *testing.T) {
	svc := newOutbox(t)
	ctx := context.Background()
	job := model.OutboxJob{ID: "o1", Kind: "telegram.alert"}
	for i := 0; i < 2; i++ {
		if err := svc.Enqueue(ctx, job); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, `select count(*) from outbox_jobs`); n != 1 {
		t.Fatalf("duplicate id enqueued %d rows", n)
	}
	// Business write fails after enqueue: the job must vanish with it.
	tx := db.Begin()
	if err := svc.EnqueueTx(tx, model.OutboxJob{ID: "o2", Kind: "k"}); err != nil {
		t.Fatal(err)
	}
	tx.Rollback()
	if n := count(t, `select count(*) from outbox_jobs where id='o2'`); n != 0 {
		t.Fatal("job survived a rolled back transaction")
	}
	if st, _, _ := outboxState(t, "o1"); st != "pending" {
		t.Fatal(st)
	}
	if err := svc.Enqueue(ctx, model.OutboxJob{}); err != model.ErrInvalidOutboxJob {
		t.Fatalf("job without id/kind accepted: %v", err)
	}
}

// 20 workers racing for 50 jobs: every job is leased exactly once.
func TestOutboxConcurrentClaimNeverDoubleLeases(t *testing.T) {
	svc := newOutbox(t)
	ctx := context.Background()
	for i := 0; i < 50; i++ {
		if err := svc.Enqueue(ctx, model.OutboxJob{ID: fmt.Sprintf("c%02d", i), Kind: "k"}); err != nil {
			t.Fatal(err)
		}
	}
	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for w := 0; w < 20; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				jobs, err := svc.Claim(ctx, fmt.Sprintf("w%d", w), 3, time.Minute)
				if err != nil {
					t.Error(err)
					return
				}
				if len(jobs) == 0 {
					return
				}
				mu.Lock()
				for _, j := range jobs {
					seen[j.ID]++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(seen) != 50 {
		t.Fatalf("claimed %d of 50", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("%s leased %d times", id, n)
		}
	}
}

// Restart: a worker dies holding a lease. After expiry another worker takes over; the dead worker's
// late result must not overwrite the new owner's.
func TestOutboxLeaseExpiryReclaimAndStaleWorker(t *testing.T) {
	svc := newOutbox(t)
	ctx := context.Background()
	svc.Enqueue(ctx, model.OutboxJob{ID: "l1", Kind: "k"})
	first, _ := svc.Claim(ctx, "dead", 1, time.Minute)
	if len(first) != 1 {
		t.Fatal("no claim")
	}
	if again, _ := svc.Claim(ctx, "other", 1, time.Minute); len(again) != 0 {
		t.Fatal("live lease was taken")
	}
	exec(t, `update outbox_jobs set locked_at = now() - interval '5 minutes' where id='l1'`)
	second, _ := svc.Claim(ctx, "other", 1, time.Minute)
	if len(second) != 1 || second[0].Attempts != 2 {
		t.Fatalf("reclaim = %+v", second)
	}
	if err := svc.Complete(ctx, "l1", "dead"); err != nil {
		t.Fatal(err)
	}
	if st, _, by := outboxState(t, "l1"); st != "running" || by != "other" {
		t.Fatalf("stale worker overwrote: %s %s", st, by)
	}
	svc.Complete(ctx, "l1", "other")
	if st, _, _ := outboxState(t, "l1"); st != "done" {
		t.Fatal(st)
	}
}

func TestOutboxFailBacksOffThenBuriesAfterMaxAttempts(t *testing.T) {
	svc := newOutbox(t)
	ctx := context.Background()
	svc.Enqueue(ctx, model.OutboxJob{ID: "f1", Kind: "k"})
	now := time.Now()
	for attempt := 1; attempt <= usecase.OutboxMaxAttempts; attempt++ {
		jobs, _ := svc.Claim(ctx, "w", 1, time.Minute)
		if len(jobs) != 1 || jobs[0].Attempts != attempt {
			t.Fatalf("attempt %d claim = %+v", attempt, jobs)
		}
		if err := svc.Fail(ctx, jobs[0], "w", "boom", now); err != nil {
			t.Fatal(err)
		}
		if attempt < usecase.OutboxMaxAttempts {
			st, _, _ := outboxState(t, "f1")
			var wait float64
			db.Raw(`select extract(epoch from available_at - now()) from outbox_jobs where id='f1'`).Row().Scan(&wait)
			if st != "retry" || wait < 20 {
				t.Fatalf("attempt %d: %s wait=%.0fs, must back off", attempt, st, wait)
			}
			if again, _ := svc.Claim(ctx, "w", 1, time.Minute); len(again) != 0 {
				t.Fatal("retry claimed before its backoff passed")
			}
			exec(t, `update outbox_jobs set available_at=now() where id='f1'`)
		}
	}
	var reason string
	db.Raw(`select last_error from outbox_jobs where id='f1'`).Row().Scan(&reason)
	if st, _, _ := outboxState(t, "f1"); st != "dead" || reason != "boom" {
		t.Fatalf("final = %s %q", st, reason)
	}
}
