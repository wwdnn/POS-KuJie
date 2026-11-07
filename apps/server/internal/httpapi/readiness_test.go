package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/thekujie/server/internal/application"
)

type failingReadiness struct{}

func (failingReadiness) Ping(context.Context) error { return errors.New("database unavailable") }

func TestReadyzChecksExternalDependency(t *testing.T) {
	handler := NewRouterWithServices(
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		&application.Services{},
		failingReadiness{},
	)
	request := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
}
