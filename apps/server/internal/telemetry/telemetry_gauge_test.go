package telemetry

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// Failure injection: a broken stats source must not break the scrape.
func TestScrapeSurvivesStatsFailure(t *testing.T) {
	tm := New()
	tm.WatchStats(func() (Stats, error) { return Stats{}, errors.New("db down") })
	rec := httptest.NewRecorder()
	tm.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "thekujie_outbox_pending 0") {
		t.Fatalf("scrape failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestConditionsThresholds(t *testing.T) {
	fire := func(st Stats, ready bool) map[string]bool {
		m := map[string]bool{}
		for _, c := range Conditions(st, ready) {
			m[c.Name] = c.Firing
		}
		return m
	}
	if m := fire(Stats{OutboxPending: 100, OutboxOldest: 300}, true); m["outbox_backlog"] || m["not_ready"] {
		t.Fatalf("limits are exclusive: %v", m)
	}
	if !fire(Stats{OutboxPending: 101}, true)["outbox_backlog"] || !fire(Stats{OutboxOldest: 301}, true)["outbox_backlog"] || !fire(Stats{}, false)["not_ready"] {
		t.Fatal("thresholds not firing")
	}
}
