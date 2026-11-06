package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
	"golang.org/x/crypto/bcrypt"
)

// p7Setup boots a router with STATE_FILE pointing into a temp dir, creates
// admin+cashier, opens a session with the drawer amount — the way a
// production first boot does.
func p7Setup(t *testing.T) (http.Handler, string, string, string) {
	t.Helper()
	state := filepath.Join(t.TempDir(), "state.json")
	t.Setenv("STATE_FILE", state)
	s := store.NewMemory()
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	for _, u := range []domain.StaffUser{
		{ID: "admin", Username: "admin", Role: domain.Admin, PasswordHash: string(hash), Active: true},
		{ID: "kasir", Username: "kasir", Role: domain.Cashier, PasswordHash: string(hash), Active: true},
	} {
		if err := s.AddUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	h := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), s)
	login := func(username string) string {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/staff/auth/login", strings.NewReader(`{"username":"`+username+`","password":"secret"}`)))
		if w.Code != 200 {
			t.Fatalf("login %s = %d %s", username, w.Code, w.Body.String())
		}
		return jsonOf(t, w.Body.String())["data"].(map[string]any)["token"].(string)
	}
	admin := login("admin")
	cashier := login("kasir")
	act := func(body string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/staff/actions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+admin)
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("action %s = %d %s", body, w.Code, w.Body.String())
		}
	}
	act(`{"action_id":"p7-open","type":"session.open","payload":{"session_id":"p7s1","cash_account_id":"drawer","physical_amount_rp":100000},"occurred_at":"2026-11-05T02:00:00Z"}`)
	return h, admin, cashier, state
}

func TestP7StateSurvivesRestart(t *testing.T) {
	h, admin, _, state := p7Setup(t)
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/staff/operational-sessions/current", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("current=%d %s", w.Code, w.Body.String())
	}
	var cur struct {
		Data struct {
			SessionID string `json:"session_id"`
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &cur); err != nil {
		t.Fatal(err)
	}
	if cur.Data.SessionID == "" {
		t.Fatalf("no session: %s", w.Body.String())
	}

	if _, err := os.Stat(state); err != nil {
		t.Fatalf("mutation acknowledged but state file missing: %v", err)
	}
	bundle, err := store.LoadBundle(state)
	if err != nil {
		t.Fatal(err)
	}
	if bundle.Staff.Current != cur.Data.SessionID {
		t.Fatalf("persisted=%s live=%s", bundle.Staff.Current, cur.Data.SessionID)
	}

	// restart: fresh store + router, same STATE_FILE
	s2 := store.NewMemory()
	hash, _ := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	_ = s2.AddUser(t.Context(), domain.StaffUser{ID: "admin", Username: "admin", Role: domain.Admin, PasswordHash: string(hash), Active: true})
	h2 := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), s2)
	w2 := login(t, h2, "admin")
	cur2 := authed(t, h2, "GET", "/api/v1/staff/operational-sessions/current", w2)
	if !strings.Contains(cur2, cur.Data.SessionID) {
		t.Fatalf("session lost after restart: %s", cur2)
	}
}

func TestP7HistoryAdminOnly(t *testing.T) {
	h, admin, cashier, _ := p7Setup(t)
	id := "p7s1"
	cashierResp := authed(t, h, "GET", "/api/v1/staff/history?session_id="+id, cashier)
	if !strings.Contains(cashierResp, "403") && !strings.Contains(cashierResp, "FORBIDDEN") {
		t.Fatalf("cashier history=%s", cashierResp)
	}
	adminResp := authed(t, h, "GET", "/api/v1/staff/history?session_id="+id, admin)
	if !strings.Contains(adminResp, "cash_movements") {
		t.Fatalf("history=%s", adminResp)
	}
	missing := authed(t, h, "GET", "/api/v1/staff/history?session_id=nope", admin)
	if !strings.Contains(missing, "404") && !strings.Contains(missing, "NOT_FOUND") {
		t.Fatalf("missing=%s", missing)
	}
}

func TestP7ExportClosedOnlyAndIdempotent(t *testing.T) {
	var calls int
	sheets := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer sheets.Close()
	t.Setenv("SHEETS_WEBHOOK_URL", sheets.URL)
	h, admin, _, _ := p7Setup(t)
	id := "p7s1"

	// export before close -> 409
	preCode, preBody := authedJSON(t, h, "POST", "/api/v1/admin/sessions/"+id+"/export", admin, nil)
	if preCode != 409 {
		t.Fatalf("export open=%d %s", preCode, preBody)
	}

	act := func(body string) string {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/staff/actions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+admin)
		h.ServeHTTP(w, req)
		return w.Body.String()
	}
	act(`{"action_id":"p7-stop","type":"session.stop_orders","payload":{"expected_version":1},"occurred_at":"2026-11-05T09:00:00Z"}`)
	countCode, countBody := authedJSON(t, h, "POST", "/api/v1/staff/cash-counts", admin, map[string]any{
		"account_id": "drawer", "physical_amount_rp": 100000,
	})
	if countCode != 201 {
		t.Fatalf("count=%d %s", countCode, countBody)
	}
	var countResp struct {
		Data struct {
			CountID string `json:"count_id"`
		}
	}
	if err := json.Unmarshal([]byte(countBody), &countResp); err != nil {
		t.Fatal(err)
	}
	closeCode, closeBody := authedJSON(t, h, "POST", "/api/v1/staff/operational-sessions/"+id+"/close", admin, map[string]any{
		"final_count_id": countResp.Data.CountID, "declared_paper_entries_complete": true,
	})
	if closeCode != 200 {
		t.Fatalf("close=%d %s", closeCode, closeBody)
	}

	for i := 0; i < 2; i++ {
		expCode, expBody := authedJSON(t, h, "POST", "/api/v1/admin/sessions/"+id+"/export", admin, nil)
		if expCode != 200 || !strings.Contains(expBody, `"exported":true`) {
			t.Fatalf("export=%d %s", expCode, expBody)
		}
	}
	if calls != 1 {
		t.Fatalf("sheets calls=%d, want idempotent single call", calls)
	}
}

func TestP7BackupEndpointAndStatus(t *testing.T) {
	h, admin, _, _ := p7Setup(t)
	t.Setenv("BACKUP_DIR", filepath.Join(t.TempDir(), "backups"))
	resCode, resBody := authedJSON(t, h, "POST", "/api/v1/admin/backups", admin, nil)
	if resCode != 201 || !strings.Contains(resBody, `"backed_up":true`) {
		t.Fatalf("backup=%d %s", resCode, resBody)
	}
	status := authed(t, h, "GET", "/api/v1/admin/operations/status", admin)
	if !strings.Contains(status, "backup") {
		t.Fatalf("status=%s", status)
	}
	ready := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, ready)
	if w.Code != 200 {
		t.Fatalf("readyz=%d %s", w.Code, w.Body.String())
	}
}

func login(t *testing.T, h http.Handler, username string) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/staff/auth/login", strings.NewReader(`{"username":"`+username+`","password":"secret"}`)))
	if w.Code != 200 {
		t.Fatalf("login=%d", w.Code)
	}
	return jsonOf(t, w.Body.String())["data"].(map[string]any)["token"].(string)
}

func authed(t *testing.T, h http.Handler, method, path, token string) string {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return fmtStatus(w.Code) + " " + w.Body.String()
}

func authedJSON(t *testing.T, h http.Handler, method, path, token string, body any) (int, string) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func fmtStatus(code int) string {
	return http.StatusText(code) + "(" + strconv.Itoa(code) + ")"
}
