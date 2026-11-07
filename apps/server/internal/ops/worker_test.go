package ops_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/ops"
	"github.com/thekujie/server/internal/postgres"
)

func workerFixture(t *testing.T, url string) (*ops.Worker, *application.OutboxService, func(string) string, func(string)) {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	ctx := context.Background()
	pool, err := postgres.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	pool.Exec(ctx, `delete from outbox_jobs`)
	t.Cleanup(func() { pool.Exec(ctx, `delete from outbox_jobs`) })
	svc := postgres.NewServices(pool, nil).Outbox
	w := &ops.Worker{Outbox: svc, Integrations: ops.NewIntegrations(url+"/sheets", url+"/telegram", "chat"),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), ID: "w1", Concurrency: 4, Lease: time.Minute, Interval: 10 * time.Millisecond, Now: time.Now}
	status := func(id string) string {
		var s string
		pool.QueryRow(ctx, `select status from outbox_jobs where id=$1`, id).Scan(&s)
		return s
	}
	due := func(id string) { pool.Exec(ctx, `update outbox_jobs set available_at=now() where id=$1`, id) }
	return w, svc, status, due
}

// Partial failure: Telegram is down while Sheets is up. The Sheets job
// completes, the Telegram job waits for retry, and nothing is lost or doubled.
func TestWorkerPartialFailureThenRecovery(t *testing.T) {
	var sheets, telegram atomic.Int32
	telegramUp := atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sheets":
			sheets.Add(1)
		case "/telegram":
			telegram.Add(1)
			if !telegramUp.Load() {
				w.WriteHeader(502)
				return
			}
		}
	}))
	defer srv.Close()
	w, svc, status, due := workerFixture(t, srv.URL)
	ctx := context.Background()
	svc.Enqueue(ctx, application.OutboxJob{ID: "export:s1", Kind: ops.KindSheetsExport, Payload: []byte(`{"session_id":"s1","report":{"sales":1}}`)})
	svc.Enqueue(ctx, application.OutboxJob{ID: "alert:1", Kind: ops.KindTelegramAlert, Payload: []byte(`{"key":"outbox","detail":"x","active":true}`)})
	if n, err := w.RunOnce(ctx); err != nil || n != 2 {
		t.Fatalf("run = %d %v", n, err)
	}
	if status("export:s1") != "done" || status("alert:1") != "retry" {
		t.Fatalf("states = %s / %s", status("export:s1"), status("alert:1"))
	}
	// Nothing is due until backoff passes, so a second pass must not hammer Telegram.
	if n, _ := w.RunOnce(ctx); n != 0 || telegram.Load() != 1 {
		t.Fatalf("retried inside backoff: n=%d calls=%d", n, telegram.Load())
	}
	telegramUp.Store(true)
	due("alert:1")
	if n, err := w.RunOnce(ctx); err != nil || n != 1 {
		t.Fatalf("recovery run = %d %v", n, err)
	}
	// Each effect landed exactly once: Sheets was never repeated, Telegram succeeded on the retry.
	if status("alert:1") != "done" || sheets.Load() != 1 || telegram.Load() != 2 {
		t.Fatalf("status=%s sheets=%d telegram=%d", status("alert:1"), sheets.Load(), telegram.Load())
	}
}

// Restart: a worker that died mid-job leaves it leased. A new worker finishes
// it once, and the receiver sees one Idempotency-Key for the session.
func TestWorkerRestartCompletesAbandonedJobOnce(t *testing.T) {
	var sheets atomic.Int32
	var key atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sheets.Add(1)
		key.Store(r.Header.Get("Idempotency-Key"))
	}))
	defer srv.Close()
	w, svc, status, _ := workerFixture(t, srv.URL)
	ctx := context.Background()
	svc.Enqueue(ctx, application.OutboxJob{ID: "export:s2", Kind: ops.KindSheetsExport, Payload: []byte(`{"session_id":"s2","report":{}}`)})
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
	if status("export:s2") != "done" || sheets.Load() != 1 || key.Load() != "s2" {
		t.Fatalf("status=%s calls=%d key=%v", status("export:s2"), sheets.Load(), key.Load())
	}
}

func TestWorkerUnknownKindWaitsInsteadOfBeingDropped(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	w, svc, status, _ := workerFixture(t, srv.URL)
	ctx := context.Background()
	svc.Enqueue(ctx, application.OutboxJob{ID: "x1", Kind: "drive.upload"})
	w.RunOnce(ctx)
	if status("x1") != "retry" {
		t.Fatalf("unknown kind is kept for a newer worker, not dropped; got %s", status("x1"))
	}
}
