package httpapi

import (
	"encoding/json"
	"fmt"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
	"golang.org/x/crypto/bcrypt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestLoginRateLimitAndRoles(t *testing.T) {
	s := store.NewMemory()
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	for _, u := range []domain.StaffUser{{ID: "a", Username: "admin", Role: domain.Admin, PasswordHash: string(hash), Active: true}, {ID: "c", Username: "cashier", Role: domain.Cashier, PasswordHash: string(hash), Active: true}} {
		if err := s.AddUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	h := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), s)
	request := func(path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for i := 0; i < 5; i++ {
		w := request("/api/v1/staff/auth/login", "", `{"username":"admin","password":"wrong"}`)
		if w.Code != 401 {
			t.Fatalf("failure %d status %d", i, w.Code)
		}
	}
	if w := request("/api/v1/staff/auth/login", "", `{"username":"admin","password":"secret"}`); w.Code != 429 {
		t.Fatalf("locked status %d", w.Code)
	}
	w := request("/api/v1/staff/auth/login", "", `{"username":"cashier","password":"secret"}`)
	if w.Code != 200 {
		t.Fatalf("login status %d", w.Code)
	}
	var result struct {
		Data struct {
			Token string `json:"token"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"action_id": "cat1", "type": "catalog.upsert_category", "payload": map[string]any{"category_id": "a", "name": "A", "active": true, "version": 0}, "occurred_at": "2026-11-04T00:00:00Z"}
	b, _ := json.Marshal(payload)
	if w := request("/api/v1/staff/actions", result.Data.Token, string(b)); w.Code != 403 {
		t.Fatalf("cashier catalog status %d", w.Code)
	}

}

func TestConcurrentOpenThroughHTTP(t *testing.T) {
	s := store.NewMemory()
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	u := domain.StaffUser{ID: "c", Username: "cashier", Role: domain.Cashier, PasswordHash: string(hash), Active: true}
	if err := s.AddUser(t.Context(), u); err != nil {
		t.Fatal(err)
	}
	h := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), s)
	login := httptest.NewRecorder()
	h.ServeHTTP(login, httptest.NewRequest(http.MethodPost, "/api/v1/staff/auth/login", strings.NewReader(`{"username":"cashier","password":"secret"}`)))
	var auth struct {
		Data struct {
			Token string `json:"token"`
		}
	}
	if err := json.Unmarshal(login.Body.Bytes(), &auth); err != nil {
		t.Fatal(err)
	}
	statuses := make([]int, 2)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := fmt.Sprintf(`{"action_id":"open-%d","type":"session.open","payload":{"session_id":"session-%d","physical_amount_rp":1000},"occurred_at":"2026-11-04T00:00:00Z"}`, i, i)
			r := httptest.NewRequest(http.MethodPost, "/api/v1/staff/actions", strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+auth.Data.Token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			statuses[i] = w.Code
		}(i)
	}
	wg.Wait()
	if !((statuses[0] == 200 && statuses[1] == 409) || (statuses[0] == 409 && statuses[1] == 200)) {
		t.Fatalf("statuses=%v", statuses)
	}
}
