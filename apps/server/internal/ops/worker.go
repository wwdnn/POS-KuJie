package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/thekujie/server/internal/application"
)

const (
	KindTelegramAlert = "telegram.alert"
	KindSheetsExport  = "sheets.export"
)

// Worker drains the outbox with bounded concurrency. A job failure is recorded
// on the job and never reaches the transaction that queued it.
type Worker struct {
	Outbox       *application.OutboxService
	Integrations *Integrations
	Logger       *slog.Logger
	ID           string
	Concurrency  int
	Lease        time.Duration
	Interval     time.Duration
	Now          func() time.Time
}

type alertPayload struct {
	Key    string `json:"key"`
	Detail string `json:"detail"`
	Active bool   `json:"active"`
}

type exportPayload struct {
	SessionID string          `json:"session_id"`
	Report    json.RawMessage `json:"report"`
}

func (w *Worker) handle(ctx context.Context, job application.OutboxJob) error {
	switch job.Kind {
	case KindTelegramAlert:
		var p alertPayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return err
		}
		return w.Integrations.SendAlert(ctx, p.Key, p.Detail, p.Active)
	case KindSheetsExport:
		var p exportPayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return err
		}
		return w.Integrations.ExportSession(ctx, p.SessionID, p.Report)
	}
	return fmt.Errorf("unknown outbox kind %q", job.Kind)
}

// RunOnce claims up to Concurrency jobs and runs them in parallel; it returns
// how many it processed. The lease outlives the job timeout, so a live worker
// never loses a job it is still running.
func (w *Worker) RunOnce(ctx context.Context) (int, error) {
	jobs, err := w.Outbox.Claim(ctx, w.ID, w.Concurrency, w.Lease)
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	for _, job := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			jobCtx, cancel := context.WithTimeout(ctx, w.Lease/2)
			defer cancel()
			if err := w.handle(jobCtx, job); err != nil {
				w.Logger.Warn("outbox job failed", "job", job.ID, "kind", job.Kind, "attempt", job.Attempts, "error", err)
				if ferr := w.Outbox.Fail(context.WithoutCancel(ctx), job, w.ID, err.Error(), w.Now()); ferr != nil {
					w.Logger.Error("outbox fail not recorded", "job", job.ID, "error", ferr)
				}
				return
			}
			if cerr := w.Outbox.Complete(context.WithoutCancel(ctx), job.ID, w.ID); cerr != nil {
				w.Logger.Error("outbox complete not recorded", "job", job.ID, "error", cerr)
			}
		}()
	}
	wg.Wait()
	return len(jobs), nil
}

// Run polls until ctx ends, draining immediately while there is work. Stopping
// it loses nothing: unfinished jobs stay in the table and are reclaimed.
func (w *Worker) Run(ctx context.Context) {
	for {
		n, err := w.RunOnce(ctx)
		if err != nil {
			w.Logger.Error("outbox claim failed", "error", err)
		}
		if n > 0 && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(w.Interval):
		}
	}
}
