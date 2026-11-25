package telegram

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestAlertOnlyTransitions(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	g := New(server.URL, "chat")
	for _, active := range []bool{true, true, false, false} {
		if err := g.Alert(context.Background(), "server", "state", active); err != nil {
			t.Fatal(err)
		}
	}

	if calls.Load() != 2 {
		t.Fatalf("telegram calls=%d; want detected+recovered only", calls.Load())
	}
}

func TestMissingDestinationRemainsVisible(t *testing.T) {
	g := New("", "")
	if err := g.Alert(context.Background(), "backup", "disk full", true); err == nil {
		t.Fatal("missing telegram destination accepted")
	}
	if _, last := g.Status(); last == "" {
		t.Fatal("failure not recorded")
	}
}

// A failed Telegram send must be retried on the next sample, not swallowed as a duplicate.
func TestAlertRetriesAfterFailedSend(t *testing.T) {
	var calls atomic.Int32
	status := http.StatusInternalServerError
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(status)
	}))
	defer server.Close()
	g := New(server.URL, "chat")
	if err := g.Alert(context.Background(), "outbox_backlog", "x", true); err == nil {
		t.Fatal("expected failure")
	}

	status = http.StatusOK
	if err := g.Alert(context.Background(), "outbox_backlog", "x", true); err != nil {
		t.Fatal(err)
	}
	if err := g.Alert(context.Background(), "outbox_backlog", "x", true); err != nil || calls.Load() != 2 {
		t.Fatalf("delivered state must dedup: calls=%d err=%v", calls.Load(), err)
	}
}
