package test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"golang.org/x/crypto/bcrypt"
)

// testPassword is the password of every seeded account. It never leaves the test binary.
const testPassword = "secret"

// every data table the access features touch, children first. Later features append theirs.
const truncateSQL = `truncate processed_actions, work_dispatches, fulfillment_records, refund_disbursements, refunds, payment_verifications, payments, work_requirements, order_item_options, order_items,
	orders, order_corrections, print_attempts, print_jobs, sync_quarantine, emergency_notes, reserve_unavailable_items, change_log, ticket_template, receipt_template, qris_settings, media_objects,
	menu_option_group_links, menu_options, menu_items, option_groups, work_groups, menu_categories, audit_log, customer_sessions, cafe_tables,
	operational_sessions, cash_accounts, outbox_jobs, login_attempts, staff_sessions, staff_users
	restart identity cascade`

// newApp: fresh app + clean, seeded DB. Cleanup wipes again.
func newApp(t *testing.T) *fiber.App {
	t.Helper()
	if db == nil {
		t.Skip("DATABASE_URL is not configured")
	}
	wipe := func() {
		if err := db.Exec(truncateSQL).Error; err != nil {
			t.Fatal(err)
		}
		// single-row tables: reset, never truncate
		db.Exec(`update publication_state set position=0`)
		db.Exec(`update cash_settings set cash_rounding_mode='none', rounding_multiple_rp=0, takeaway_fee_rp=2000, revision=1`)
	}
	wipe()
	t.Cleanup(wipe)
	seedUser(t, "admin", "admin", "admin", testPassword, true)
	seedUser(t, "cashier", "cashier", "cashier", testPassword, true)
	exec(t, `insert into cash_accounts(id,name,kind) values ('drawer','Laci','drawer'),('cafe','Kafe','cafe')`)
	return buildApp()
}

func exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if err := db.Exec(sql, args...).Error; err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Raw(sql, args...).Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

// seedUser inserts an account directly (MinCost keeps the suite fast).
func seedUser(t *testing.T, id, username, role, password string, active bool) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	exec(t, `insert into staff_users(id,username,name,role,password_hash,active) values (?,?,?,?,?,?)`,
		id, username, username, role, string(hash), active)
}

func seedTable(t *testing.T, id string) {
	t.Helper()
	exec(t, `insert into cafe_tables(id,name,qr_token_hash,version) values (?,?,decode(md5(?),'hex'),1)`, id, id, id)
}

// request sends one request; header tweaks go through apply.
func request(t *testing.T, app *fiber.App, method, path, token, body string, apply ...func(*http.Request)) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, reader)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for _, f := range apply {
		f(r)
	}
	res, err := app.Test(r, -1)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// do returns status and body text.
func do(t *testing.T, app *fiber.App, method, path, token, body string) (int, string) {
	t.Helper()
	res := request(t, app, method, path, token, body)
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func loginBody(username, password string) string {
	return fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)
}

func tokenOf(t *testing.T, raw string) string {
	t.Helper()
	var body struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil || body.Data.Token == "" {
		t.Fatalf("login returned no token: %s", raw)
	}
	return body.Data.Token
}

// login: bearer token through the real endpoint, so a broken session path fails here.
func login(t *testing.T, app *fiber.App, username string) string {
	t.Helper()
	code, body := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody(username, testPassword))
	if code != 200 {
		t.Fatalf("login %s = %d %s", username, code, body)
	}
	return tokenOf(t, body)
}

// loginAsBoth: admin and cashier tokens.
func loginAsBoth(t *testing.T, app *fiber.App) (admin, cashier string) {
	t.Helper()
	return login(t, app, "admin"), login(t, app, "cashier")
}

func deactivate(t *testing.T, username string) {
	t.Helper()
	exec(t, `update staff_users set active=false where username=?`, username)
}
