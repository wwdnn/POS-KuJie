package config

import (
	"encoding/json"
	"io"
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/model"
)

func TestErrorHandlerRendersProblemJSON(t *testing.T) {
	app := fiber.New(fiber.Config{ErrorHandler: NewErrorHandler()})
	app.Get("/p", func(*fiber.Ctx) error {
		return model.NewProblem(409, "VERSION_CONFLICT", "Konflik", "Versi sudah berubah.")
	})
	app.Get("/boom", func(*fiber.Ctx) error { return io.ErrUnexpectedEOF })

	resp, _ := app.Test(httptest.NewRequest("GET", "/p", nil))
	var body map[string]any
	b, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(b, &body)
	if resp.StatusCode != 409 || resp.Header.Get("Content-Type") != "application/problem+json" ||
		body["code"] != "VERSION_CONFLICT" || body["type"] != "https://thekujie.local/problems/version_conflict" {
		t.Fatalf("problem: %d %s %v", resp.StatusCode, resp.Header.Get("Content-Type"), body)
	}

	resp, _ = app.Test(httptest.NewRequest("GET", "/boom", nil))
	b, _ = io.ReadAll(resp.Body)
	if resp.StatusCode != 500 || string(b) == "" || json.Valid(b) == false {
		t.Fatalf("500 body: %d %s", resp.StatusCode, b)
	}
	if string(b) != "" && contains(string(b), "EOF") {
		t.Fatalf("internal error leaked: %s", b)
	}

	resp, _ = app.Test(httptest.NewRequest("GET", "/missing", nil))
	if resp.StatusCode != 404 || resp.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("404: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
