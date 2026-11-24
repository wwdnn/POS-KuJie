package test

import (
	"strings"
	"testing"
)

func TestHealthzAndVersionAreOpen(t *testing.T) {
	app := newApp(t)
	if code, body := do(t, app, "GET", "/healthz", "", ""); code != 200 || !strings.Contains(body, `"ok"`) {
		t.Fatalf("healthz = %d %s", code, body)
	}
	if code, body := do(t, app, "GET", "/version", "", ""); code != 200 || !strings.Contains(body, `"build"`) {
		t.Fatalf("version = %d %s", code, body)
	}
}
