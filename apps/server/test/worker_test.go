package test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thekujie/server/internal/delivery/job"
	"github.com/thekujie/server/internal/gateway/sheets"
	"github.com/thekujie/server/internal/gateway/telegram"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"github.com/thekujie/server/internal/usecase"
)

func workerFixture(t *testing.T, url string) (*job.OutboxWorker, *usecase.OutboxUseCase) {
	t.Helper()
	newApp(t)
	svc := usecase.NewOutboxUseCase(db, log, nil, repository.NewOutboxRepository())
	w := &job.OutboxWorker{UseCase: svc, Sheets: sheets.New(url + "/sheets"), Telegram: telegram.New(url+"/telegram", "chat"),
		Log: log, ID: "w1", Concurrency: 4, Lease: time.Minute, Interval: 10 * time.Millisecond, Now: time.Now}
	return w, svc
}

// Partial failure: Telegram is down while Sheets is up. The Sheets job completes, the Telegram job
// waits for retry, and nothing is lost or doubled.
func TestWorkerPartialFailureThenRecovery(t *testing.T) {
	var sheetsCalls, telegramCalls atomic.Int32
	telegramUp := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sheets":
			sheetsCalls.Add(1)
		case "/telegram":
			telegramCalls.Add(1)
			if !telegramUp.Load() {
				w.WriteHeader(502)
				return
			}
		}
	}))
	defer srv.Close()
	w, svc := workerFixture(t, srv.URL)
	ctx := context.Background()
	svc.Enqueue(ctx, model.OutboxJob{ID: "export:s1", Kind: model.ExportJobKind, Payload: []byte(`{"session_id":"s1","report":{"sales":1}}`)})
	svc.Enqueue(ctx, model.OutboxJob{ID: "alert:1", Kind: model.AlertJobKind, Payload: []byte(`{"key":"outbox","detail":"x","active":true}`)})
	if n, err := w.RunOnce(ctx); err != nil || n != 2 {
		t.Fatalf("run = %d %v", n, err)
	}
	if a, b := stateOf(t, "export:s1"), stateOf(t, "alert:1"); a != "done" || b != "retry" {
		t.Fatalf("states = %s / %s", a, b)
	}
	// Nothing is due until backoff passes, so a second pass must not hammer Telegram.
	if n, _ := w.RunOnce(ctx); n != 0 || telegramCalls.Load() != 1 {
		t.Fatalf("retried inside backoff: n=%d calls=%d", n, telegramCalls.Load())
	}
	telegramUp.Store(true)
	exec(t, `update outbox_jobs set available_at=now() where id='alert:1'`)
	if n, err := w.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("recovery run = %d %v", n, err)
	}
	// Each effect landed exactly once: Sheets was never repeated, Telegram succeeded on the retry.
	if s := stateOf(t, "alert:1"); s != "done" || sheetsCalls.Load() != 1 || telegramCalls.Load() != 2 {
		t.Fatalf("status=%s sheets=%d telegram=%d", s, sheetsCalls.Load(), telegramCalls.Load())
	}
}

// Restart: a worker that died mid-job leaves it leased. A new worker finishes it once, and the
// receiver sees one Idempotency-Key for the session.
func TestWorkerRestartCompletesAbandonedJobOnce(t *testing.T) {
	var calls atomic.Int32
	var key atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		key.Store(r.Header.Get("Idempotency-Key"))
	}))
	defer srv.Close()
	w, svc := workerFixture(t, srv.URL)
	ctx := context.Background()
	svc.Enqueue(ctx, model.OutboxJob{ID: "export:s2", Kind: model.ExportJobKind, Payload: []byte(`{"session_id":"s2","report":{}}`)})
	w.Lease = 400 * time.Millisecond
	if jobs, _ := svc.Claim(ctx, "crashed", 1, w.Lease); len(jobs) != 1 {
		t.Fatal("setup claim")
	}
	if n, _ := w.RunOnce(ctx); n != 0 {
		t.Fatal("job taken while the crashed worker's lease was still live")
	}
	time.Sleep(450 * time.Millisecond) // lease expires: the old worker is gone
	if n, err := w.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("takeover = %d %v", n, err)
	}
	if n, _ := w.RunOnce(ctx); n != 0 {
		t.Fatal("finished job ran again")
	}
	if s := stateOf(t, "export:s2"); s != "done" || calls.Load() != 1 || key.Load() != "s2" {
		t.Fatalf("status=%s calls=%d key=%v", s, calls.Load(), key.Load())
	}
}

func TestWorkerUnknownKindWaitsInsteadOfBeingDropped(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	w, svc := workerFixture(t, srv.URL)
	ctx := context.Background()
	svc.Enqueue(ctx, model.OutboxJob{ID: "x1", Kind: "drive.upload"})
	w.RunOnce(ctx)
	if s := stateOf(t, "x1"); s != "retry" {
		t.Fatalf("unknown kind is kept for a newer worker, not dropped; got %s", s)
	}
}

func stateOf(t *testing.T, id string) string {
	t.Helper()
	s, _, _ := outboxState(t, id)
	return s
}
