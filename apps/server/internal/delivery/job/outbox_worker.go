// Package job holds the background entry points (outbox worker). Like delivery/http they only
// decode and delegate: leasing and retry live in the usecase, I/O in the gateways.
package job

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/gateway/sheets"
	"github.com/thekujie/server/internal/gateway/telegram"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

// OutboxWorker drains the outbox with bounded concurrency. A job failure is recorded on the job and
// never reaches the transaction that queued it.
type OutboxWorker struct {
	UseCase     *usecase.OutboxUseCase
	Sheets      *sheets.Gateway
	Telegram    *telegram.Gateway
	Log         *logrus.Logger
	ID          string
	Concurrency int
	Lease       time.Duration
	Interval    time.Duration
	Now         func() time.Time
}

func (w *OutboxWorker) handle(ctx context.Context, job model.OutboxJob) error {
	switch job.Kind {
	case model.AlertJobKind:
		var p model.AlertPayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return err
		}
		return w.Telegram.SendAlert(ctx, p.Key, p.Detail, p.Active)
	case model.ExportJobKind:
		var p model.ExportPayload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return err
		}
		return w.Sheets.ExportSession(ctx, p.SessionID, p.Report)
	}
	return fmt.Errorf("unknown outbox kind %q", job.Kind)
}

// RunOnce claims up to Concurrency jobs and runs them in parallel; it returns how many it
// processed. The lease outlives the job timeout, so a live worker never loses a job it is running.
func (w *OutboxWorker) RunOnce(ctx context.Context) (int, error) {
	jobs, err := w.UseCase.Claim(ctx, w.ID, w.Concurrency, w.Lease)
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			jobCtx, cancel := context.WithTimeout(ctx, w.Lease/2)
			defer cancel()
			if err := w.handle(jobCtx, j); err != nil {
				w.Log.Warnf("outbox job failed: job=%s kind=%s attempt=%d error=%v", j.ID, j.Kind, j.Attempts, err)
				if ferr := w.UseCase.Fail(context.WithoutCancel(ctx), j, w.ID, err.Error(), w.Now()); ferr != nil {
					w.Log.Errorf("outbox fail not recorded: job=%s error=%v", j.ID, ferr)
				}
				return
			}
			if cerr := w.UseCase.Complete(context.WithoutCancel(ctx), j.ID, w.ID); cerr != nil {
				w.Log.Errorf("outbox complete not recorded: job=%s error=%v", j.ID, cerr)
			}
		}()
	}
	wg.Wait()
	return len(jobs), nil
}

// Run polls until ctx ends, draining immediately while there is work. Stopping it loses nothing:
// unfinished jobs stay in the table and are reclaimed.
func (w *OutboxWorker) Run(ctx context.Context) {
	for {
		n, err := w.RunOnce(ctx)
		if err != nil {
			w.Log.Errorf("outbox claim failed: %v", err)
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
