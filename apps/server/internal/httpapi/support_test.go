package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/ops"
	"github.com/thekujie/server/internal/postgres"
	"golang.org/x/crypto/bcrypt"
)

// testPassword is the password every seeded account in these tests uses. It
// never leaves the test binary; production accounts are created by migrations
// and operators, not by this helper.
const testPassword = "secret"

// newTestAPI boots the real router over the real schema: these are the only
// tests that can prove a handler, a use case and the SQL behind it agree, so
// they run against PostgreSQL rather than a stand-in.
func newTestAPI(t *testing.T) (http.Handler, *pgxpool.Pool) {
	t.Helper()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	pool, err := postgres.Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	truncateAll(t, pool)
	seedAccounts(t, pool)
	handler := NewRouterWithServices(slog.New(slog.NewTextHandler(io.Discard, nil)), postgres.NewServices(pool, ops.NewMediaStore(t.TempDir())), pool)
	return handler, pool
}

// truncateAll wipes every data table so one test's leftovers cannot pass for
// another test's seed. Settings and the publication cursor are singleton rows
// the schema seeds once, so they are reset instead of deleted.
func truncateAll(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	wipe := func() {
		if _, err := pool.Exec(context.Background(), `truncate
			audit_log, outbox_jobs, change_log, processed_actions, print_attempts, print_jobs, ticket_template, receipt_template, qris_settings,
			cash_transfers, cash_counts, cash_ledger_entries, refund_disbursements, refund_items, refunds,
			work_dispatches, emergency_notes, order_corrections,
			fulfillment_records, work_requirements, payment_verifications, payments,
			order_item_options, order_items, orders, customer_sessions, cafe_tables,
			menu_option_group_links, menu_options, option_groups, menu_items, media_objects, work_groups, menu_categories,
			operational_sessions, cash_accounts, login_attempts, staff_sessions, staff_users
			restart identity cascade`); err != nil {
			t.Fatal(err)
		}
		// Codes are P-%05d from a sequence that truncate does not reset; without this
		// the "P-0" search test fails once the shared test DB passes 10000 orders.
		if _, err := pool.Exec(context.Background(), `alter sequence order_code_sequence restart`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(context.Background(), `update publication_state set position=0`); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(context.Background(), `update cash_settings
			set cash_rounding_mode='none', rounding_multiple_rp=0, takeaway_fee_rp=$1, revision=1
			where id=true`, domain.TakeawayFeeRp); err != nil {
			t.Fatal(err)
		}
	}
	wipe()
	t.Cleanup(wipe)
}

// seedAccounts creates the two staff logins and the two cash accounts the
// handlers assume exist. Hashing with MinCost keeps the suite fast; the cost
// used in production comes from the account creation path, not from here.
func seedAccounts(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `
		insert into staff_users(id,username,name,role,password_hash,active) values
			('admin','admin','Admin','admin',$1,true),
			('cashier','cashier','Kasir','cashier',$1,true)`, string(hash)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `
		insert into cash_accounts(id,name,kind) values
			('drawer','Laci','drawer'),
			('cafe','Kafe','cafe')`); err != nil {
		t.Fatal(err)
	}
}

// seedTable adds one table directly. A customer session is always bound to a
// table, so tests about cookies and CSRF still need one to exist.
func seedTable(t *testing.T, pool *pgxpool.Pool, tableID string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`insert into cafe_tables(id,name,qr_token_hash,version) values($1,$1,decode(md5($1),'hex'),1)`, tableID); err != nil {
		t.Fatal(err)
	}
}

// loginAs returns a staff bearer token through the real login endpoint, so a
// broken session path fails the test that needs it instead of being bypassed.
func loginAs(t *testing.T, handler http.Handler, username string) string {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/staff/auth/login",
		strings.NewReader(`{"username":"`+username+`","password":"`+testPassword+`"}`)))
	if w.Code != 200 {
		t.Fatalf("login %s = %d %s", username, w.Code, w.Body.String())
	}
	return decodeToken(t, w.Body.Bytes())
}

// decodeToken pulls the bearer token out of a login response.
func decodeToken(t *testing.T, raw []byte) string {
	t.Helper()
	var body struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.Data.Token == "" {
		t.Fatalf("login returned no token: %s", raw)
	}
	return body.Data.Token
}

// loggingAPI is newTestAPI with the router's log redirected, so a test can
// assert on what the server writes about a live login.
func loggingAPI(t *testing.T, sink io.Writer) (http.Handler, string) {
	t.Helper()
	_, pool := newTestAPI(t)
	handler := NewRouterWithServices(slog.New(slog.NewTextHandler(sink, nil)), postgres.NewServices(pool, ops.NewMediaStore(t.TempDir())), pool)
	return handler, loginAs(t, handler, "cashier")
}

// newTestAPILoggedIn is the common shape: a router plus admin and cashier
// tokens.
func newTestAPILoggedIn(t *testing.T) (http.Handler, string, string) {
	t.Helper()
	handler, _ := newTestAPI(t)
	return handler, loginAs(t, handler, "admin"), loginAs(t, handler, "cashier")
}

func doRequest(t *testing.T, handler http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, reader)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

// sessionCookie returns the "name=value" pair the server set, as a browser
// would send it back. The cookie holds the raw token, not the session id.
func sessionCookie(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == "customer_session" {
			return c.Name + "=" + c.Value
		}
	}
	return ""
}

// keyOrder sets the Idempotency-Key header a guest app would send, taken from
// the order_id in the body, so older fixtures keep describing one order each.
func keyOrder(r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/api/v1/customer/orders" || r.Body == nil {
		return
	}
	raw, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var b struct {
		OrderID string `json:"order_id"`
	}
	if json.Unmarshal(raw, &b) == nil && b.OrderID != "" {
		r.Header.Set("Idempotency-Key", b.OrderID)
	}
}
