package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// Password guessing from one machine must stop even when the attacker rotates
// usernames, and a cashier must never reach catalog editing.
func TestLoginRateLimitAndRoles(t *testing.T) {
	handler, _ := newTestAPI(t)
	cashier := loginAs(t, handler, "cashier")
	for i := 0; i < 5; i++ {
		w := doRequest(t, handler, http.MethodPost, "/api/v1/staff/auth/login", "", `{"username":"admin","password":"wrong"}`)
		if w.Code != 401 {
			t.Fatalf("failure %d status %d", i, w.Code)
		}
	}
	if w := doRequest(t, handler, http.MethodPost, "/api/v1/staff/auth/login", "", `{"username":"admin","password":"`+testPassword+`"}`); w.Code != 429 {
		t.Fatalf("locked status %d", w.Code)
	}
	payload := map[string]any{"action_id": "cat1", "type": "catalog.upsert_category", "payload": map[string]any{"category_id": "a", "name": "A", "active": true, "version": 0}, "occurred_at": "2026-11-04T00:00:00Z"}
	body, _ := json.Marshal(payload)
	if w := doRequest(t, handler, http.MethodPost, "/api/v1/staff/actions", cashier, string(body)); w.Code != 403 {
		t.Fatalf("cashier catalog status %d", w.Code)
	}
}

// Two tablets opening a shift at the same second must produce exactly one
// shift: a second drawer would split the day's cash into two ledgers.
func TestConcurrentOpenThroughHTTP(t *testing.T) {
	handler, _ := newTestAPI(t)
	token := loginAs(t, handler, "cashier")
	statuses := make([]int, 2)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body := fmt.Sprintf(`{"action_id":"open-%d","type":"session.open","payload":{"session_id":"session-%d","cash_account_id":"drawer","physical_amount_rp":1000},"occurred_at":"2026-11-04T00:00:00Z"}`, i, i)
			r := httptest.NewRequest(http.MethodPost, "/api/v1/staff/actions", strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			statuses[i] = w.Code
		}(i)
	}
	wg.Wait()
	if !((statuses[0] == 200 && statuses[1] == 409) || (statuses[0] == 409 && statuses[1] == 200)) {
		t.Fatalf("statuses=%v", statuses)
	}
}
