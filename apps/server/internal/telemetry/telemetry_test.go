package telemetry

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAlertsDedupAndRecovery(t *testing.T) {
	var sent []string
	fail := false

	a := NewAlerts(func(_ context.Context, name string, firing bool, _ string) error {
		if fail {
			return errors.New("telegram down")
		}
		sent = append(sent, name+map[bool]string{true: ":fire", false: ":ok"}[firing])
		return nil
	})

	ctx := context.Background()
	on := []Condition{{Name: "outbox", Firing: true}}
	a.Evaluate(ctx, on)
	a.Evaluate(ctx, on)

	if len(sent) != 1 {
		t.Fatalf("firing must notify once, got %v", sent)
	}

	fail = true
	a.Evaluate(ctx, []Condition{{Name: "outbox"}})
	fail = false
	a.Evaluate(ctx, []Condition{{Name: "outbox"}})
	a.Evaluate(ctx, []Condition{{Name: "outbox"}})

	if strings.Join(sent, ",") != "outbox:fire,outbox:ok" {
		t.Fatalf("recovery must retry after a failed notify and then stay quiet: %v", sent)
	}
}

func TestMiddlewareLabelsByPatternAndKeepsFlusher(t *testing.T) {
	tm := New()
	mux := http.NewServeMux()

	mux.HandleFunc("GET /orders/{id}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			t.Error("wrapper hides Flusher, SSE would break")
		}
		w.WriteHeader(404)
	})

	h := tm.Middleware(mux)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/orders/secret-token-123?token=abc", nil))

	rec := httptest.NewRecorder()
	tm.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body := rec.Body.String()

	if !strings.Contains(body, `route="/orders/{id}",status="4xx"`) {
		t.Fatalf("missing RED series:\n%s", body)
	}

	if strings.Contains(body, "secret-token-123") || strings.Contains(body, "abc") {
		t.Fatal("ids or tokens leaked into metrics")
	}
}

func TestLoggerRedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	l := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: Redact}))
	l.Info("login", "password", "hunter2", "Authorization", "Bearer abc", "user", "admin")

	out := buf.String()

	if strings.Contains(out, "hunter2") || strings.Contains(out, "Bearer abc") || !strings.Contains(out, "admin") {
		t.Fatalf("redaction wrong: %s", out)
	}
}
