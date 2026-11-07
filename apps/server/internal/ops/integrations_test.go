package ops

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestExportSessionIdempotentAndAlertOnlyTransitions(t *testing.T) {
	var sheets, telegram atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sheets":
			sheets.Add(1)
			if r.Header.Get("Idempotency-Key") != "s1" {
				t.Errorf("idempotency key=%q", r.Header.Get("Idempotency-Key"))
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body["session_id"] != "s1" {
				t.Errorf("body=%v", body)
			}
		case "/telegram":
			telegram.Add(1)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	i := NewIntegrations(server.URL+"/sheets", server.URL+"/telegram", "chat")
	if err := i.ExportSession(context.Background(), "s1", map[string]int{"sales": 1}); err != nil {
		t.Fatal(err)
	}
	if err := i.ExportSession(context.Background(), "s1", map[string]int{"sales": 1}); err != nil {
		t.Fatal(err)
	}
	if sheets.Load() != 1 {
		t.Fatalf("sheets calls=%d", sheets.Load())
	}

	for _, active := range []bool{true, true, false, false} {
		if err := i.Alert(context.Background(), "server", "state", active); err != nil {
			t.Fatal(err)
		}
	}
	if telegram.Load() != 2 {
		t.Fatalf("telegram calls=%d; want detected+recovered only", telegram.Load())
	}
}

func TestSupportingFailuresRemainVisible(t *testing.T) {
	i := NewIntegrations("", "", "")
	if err := i.ExportSession(context.Background(), "s1", map[string]int{}); err == nil {
		t.Fatal("missing sheets destination accepted")
	}
	if err := i.Alert(context.Background(), "backup", "disk full", true); err == nil {
		t.Fatal("missing telegram destination accepted")
	}
	status := i.Status()
	if status["errors"].(map[string]string)["telegram"] == "" {
		t.Fatalf("status=%v", status)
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
	i := NewIntegrations("", server.URL, "chat")
	if err := i.Alert(context.Background(), "outbox_backlog", "x", true); err == nil {
		t.Fatal("expected failure")
	}
	status = http.StatusOK
	if err := i.Alert(context.Background(), "outbox_backlog", "x", true); err != nil {
		t.Fatal(err)
	}
	if err := i.Alert(context.Background(), "outbox_backlog", "x", true); err != nil || calls.Load() != 2 {
		t.Fatalf("delivered state must dedup: calls=%d err=%v", calls.Load(), err)
	}
}
