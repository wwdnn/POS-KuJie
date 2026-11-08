package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/ops"
	"github.com/thekujie/server/internal/postgres"
)

// p7Setup boots a router with an operational session already open, the way a
// production first boot does, and returns the pool so a test can simulate a
// restart against the same data.
func p7Setup(t *testing.T) (http.Handler, string, string, *pgxpool.Pool) {
	t.Helper()
	h, pool := newTestAPI(t)
	admin, cashier := loginAs(t, h, "admin"), loginAs(t, h, "cashier")
	body := `{"action_id":"p7-open","type":"session.open","payload":{"session_id":"p7s1","cash_account_id":"drawer","physical_amount_rp":100000},"occurred_at":"2026-11-05T02:00:00Z"}`
	if w := doRequest(t, h, http.MethodPost, "/api/v1/staff/actions", admin, body); w.Code != 200 {
		t.Fatalf("action %s = %d %s", body, w.Code, w.Body.String())
	}
	return h, admin, cashier, pool
}

// A restart must not lose the open session: the shift lives in the database,
// not in the process.
func TestP7StateSurvivesRestart(t *testing.T) {
	h, admin, _, pool := p7Setup(t)
	w := doRequest(t, h, http.MethodGet, "/api/v1/staff/operational-sessions/current", admin, "")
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

	// restart: a brand-new router over the same database
	h2 := NewRouterWithServices(slog.New(slog.NewTextHandler(io.Discard, nil)), postgres.NewServices(pool, ops.NewMediaStore(t.TempDir())), pool)
	cur2 := authed(t, h2, "GET", "/api/v1/staff/operational-sessions/current", loginAs(t, h2, "admin"))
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

func TestP7ExportIsQueuedClosedOnlyAndIdempotent(t *testing.T) {
	var calls int
	sheets := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls++ }))
	defer sheets.Close()
	t.Setenv("SHEETS_WEBHOOK_URL", sheets.URL)
	h, admin, _, pool := p7Setup(t)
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
	act(`{"action_id":"p7-stop","type":"session.stop_orders","payload":{"session_id":"` + id + `","expected_version":1},"occurred_at":"2026-11-05T09:00:00Z"}`)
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
		if expCode != 202 || !strings.Contains(expBody, `"queued":true`) {
			t.Fatalf("export=%d %s", expCode, expBody)
		}
	}
	// Queued, not sent: Sheets is untouched by the request, and asking twice is one job.
	if calls != 0 {
		t.Fatalf("sheets called %d times inside the request", calls)
	}
	var jobs int
	if err := pool.QueryRow(context.Background(), `select count(*) from outbox_jobs where id=$1 and kind='sheets.export'`, "export:"+id).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("outbox jobs=%d err=%v", jobs, err)
	}
}

// On PostgreSQL the database is the backup surface (pg_dump/WAL, run by the
// operator), so the endpoint must say so explicitly instead of faking success.
func TestP7BackupEndpointIsExplicitlyUnsupported(t *testing.T) {
	h, admin, cashier, _ := p7Setup(t)
	if code, body := authedJSON(t, h, "POST", "/api/v1/admin/backups", cashier, nil); code != 403 {
		t.Fatalf("cashier backup=%d %s", code, body)
	}
	if code, body := authedJSON(t, h, "POST", "/api/v1/admin/backups", admin, nil); code != 501 || !strings.Contains(body, "BACKUP_UNSUPPORTED") {
		t.Fatalf("admin backup=%d %s", code, body)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != 200 {
		t.Fatalf("readyz=%d %s", w.Code, w.Body.String())
	}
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

// No shift is a normal state, not a failure: clients overwrite their cache with it.
func TestCurrentSessionWithoutShiftIsNotOpen(t *testing.T) {
	h, _ := newTestAPI(t)
	w := doRequest(t, h, http.MethodGet, "/api/v1/staff/operational-sessions/current", loginAs(t, h, "admin"), "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"not_open"`) {
		t.Fatalf("current=%d %s", w.Code, w.Body.String())
	}
}
