package telemetry

import (
	"context"
	"fmt"
	"time"
)

type Condition struct {
	Name   string
	Firing bool
	Detail string
}

func Conditions(st Stats, ready bool) []Condition {
	return []Condition{
		{Name: "outbox_backlog", Firing: st.OutboxPending > 100 || st.OutboxOldest > 300, Detail: fmt.Sprintf("pending=%d oldest=%.0fs", st.OutboxPending, st.OutboxOldest)},
		{Name: "not_ready", Firing: !ready, Detail: "database unreachable"},
	}
}

// Notify once per transition; a failed notify keeps old state so the next sample retries.
type Alerts struct {
	state  map[string]bool
	Notify func(ctx context.Context, name string, firing bool, detail string) error
}

func NewAlerts(notify func(context.Context, string, bool, string) error) *Alerts {
	return &Alerts{state: map[string]bool{}, Notify: notify}
}

func (a *Alerts) Evaluate(ctx context.Context, conditions []Condition) {
	for _, c := range conditions {
		if c.Firing == a.state[c.Name] {
			continue
		}
		if err := a.Notify(ctx, c.Name, c.Firing, c.Detail); err == nil {
			a.state[c.Name] = c.Firing
		}
	}
}

func (a *Alerts) Run(ctx context.Context, interval time.Duration, sample func(context.Context) []Condition) {
	tick := time.NewTicker(interval)
	defer tick.Stop()

	for {
		a.Evaluate(ctx, sample(ctx))
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
