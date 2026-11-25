package sheets

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestExportSessionIsIdempotent(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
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
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	g := New(server.URL)
	for i := 0; i < 2; i++ {
		if err := g.ExportSession(context.Background(), "s1", map[string]int{"sales": 1}); err != nil {
			t.Fatal(err)
		}
	}

	if calls.Load() != 1 {
		t.Fatalf("sheets calls=%d", calls.Load())
	}
}

func TestMissingDestinationRemainsVisible(t *testing.T) {
	if err := New("").ExportSession(context.Background(), "s1", map[string]int{}); err == nil {
		t.Fatal("missing sheets destination accepted")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer server.Close()
	g := New(server.URL)
	if err := g.ExportSession(context.Background(), "s1", map[string]int{}); err == nil {
		t.Fatal("HTTP 500 accepted")
	}

	if _, last := g.Status(); last == "" {
		t.Fatal("failure not recorded")
	}
}
