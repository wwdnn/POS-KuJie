package telemetry

import (
	"context"
	"fmt"
	"time"
)

// Condition is one alert's current state.
type Condition struct {
	Name   string
	Firing bool
	Detail string
}

// Conditions maps a snapshot to the alert rules: outbox >100 or oldest >5 min,
// and readiness (critical dependency) failing.
func Conditions(st Stats, ready bool) []Condition {
	return []Condition{
		{Name: "outbox_backlog", Firing: st.OutboxPending > 100 || st.OutboxOldest > 300, Detail: fmt.Sprintf("pending=%d oldest=%.0fs", st.OutboxPending, st.OutboxOldest)},
		{Name: "not_ready", Firing: !ready, Detail: "database unreachable"},
	}
}

// Alerts turns condition samples into transitions: one notice when a condition
// starts firing, one when it recovers, nothing in between (dedup). A failed
// notify keeps the old state, so the next sample retries instead of losing it.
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

// Run samples every interval until ctx ends. A sample error is skipped, never fatal.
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
