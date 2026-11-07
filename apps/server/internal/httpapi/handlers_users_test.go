package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
)

const newPass = "kata-sandi-baru"

func createUserBody(id, username, role string) string {
	return fmt.Sprintf(`{"user_id":%q,"username":%q,"name":"Orang Baru","role":%q,"password":%q}`, id, username, role, newPass)
}

func TestAdminCreatesUserWhoCanLoginAndPasswordIsNeverStored(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	if rec := doRequest(t, h, "POST", "/api/v1/admin/users", cashier, createUserBody("u1", "budi", "cashier")); rec.Code != 403 {
		t.Fatalf("cashier create = %d", rec.Code)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/admin/users", "", createUserBody("u1", "budi", "cashier")); rec.Code != 401 {
		t.Fatalf("anonymous create = %d", rec.Code)
	}
	rec := doRequest(t, h, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "budi", "cashier"))
	if rec.Code != 201 || strings.Contains(rec.Body.String(), newPass) || strings.Contains(rec.Body.String(), "$2a$") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	login := doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", fmt.Sprintf(`{"username":"budi","password":%q}`, newPass))
	if login.Code != 200 {
		t.Fatalf("new user login = %d %s", login.Code, login.Body.String())
	}
	// resend of the same request is the same answer, not a second user
	if rec := doRequest(t, h, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "budi", "cashier")); rec.Code != 200 {
		t.Fatalf("resend = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, h, "POST", "/api/v1/admin/users", admin, createUserBody("u2", "budi", "cashier")); rec.Code != 409 {
		t.Fatalf("duplicate username = %d", rec.Code)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "lain", "cashier")); rec.Code != 409 {
		t.Fatalf("id reused = %d", rec.Code)
	}
	if n := count(t, pool, `select count(*) from staff_users where username in ('budi','lain')`); n != 1 {
		t.Fatalf("users = %d", n)
	}
	// nothing the admin typed may leak into the audit trail
	if n := count(t, pool, `select count(*) from audit_log where entity_type='user' and (metadata::text like '%'||$1||'%' or reason like '%'||$1||'%')`, newPass); n != 0 {
		t.Fatal("password reached the audit log")
	}
	if n := count(t, pool, `select count(*) from audit_log where action='user.create' and entity_id='u1'`); n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
	for name, body := range map[string]string{
		"short password": `{"user_id":"x","username":"abcd","name":"N","role":"cashier","password":"short"}`,
		"long password":  `{"user_id":"x","username":"abcd","name":"N","role":"cashier","password":"` + strings.Repeat("a", 73) + `"}`,
		"bad role":       `{"user_id":"x","username":"abcd","name":"N","role":"owner","password":"` + newPass + `"}`,
		"bad username":   `{"user_id":"x","username":"A B","name":"N","role":"cashier","password":"` + newPass + `"}`,
		"no name":        `{"user_id":"x","username":"abcd","name":"","role":"cashier","password":"` + newPass + `"}`,
		"unknown field":  `{"user_id":"x","username":"abcd","name":"N","role":"cashier","password":"` + newPass + `","active":false}`,
	} {
		if rec := doRequest(t, h, "POST", "/api/v1/admin/users", admin, body); rec.Code != 400 {
			t.Errorf("%s = %d", name, rec.Code)
		}
	}
	list := doRequest(t, h, "GET", "/api/v1/admin/users", admin, "")
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"budi"`) || strings.Contains(list.Body.String(), "password") || strings.Contains(list.Body.String(), "$2a$") {
		t.Fatalf("list = %d %s", list.Code, list.Body.String())
	}
	if rec := doRequest(t, h, "GET", "/api/v1/admin/users", cashier, ""); rec.Code != 403 {
		t.Fatalf("cashier list = %d", rec.Code)
	}
}

func TestDeactivateEndsSessionsAndBlocksLogin(t *testing.T) {
	h, _, admin, _ := qrisFixture(t)
	doRequest(t, h, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "budi", "cashier"))
	tok := decodeToken(t, doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", fmt.Sprintf(`{"username":"budi","password":%q}`, newPass)).Body.Bytes())
	if rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions", tok, ""); rec.Code != 200 {
		t.Fatalf("before = %d", rec.Code)
	}
	if rec := doRequest(t, h, "PATCH", "/api/v1/admin/users/u1", admin, `{"active":false}`); rec.Code != 200 {
		t.Fatalf("deactivate = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions", tok, ""); rec.Code != 401 {
		t.Fatalf("old token after deactivate = %d, want 401", rec.Code)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", fmt.Sprintf(`{"username":"budi","password":%q}`, newPass)); rec.Code == 200 {
		t.Fatal("deactivated user logged in")
	}
	if rec := doRequest(t, h, "PATCH", "/api/v1/admin/users/u1", admin, `{"active":true,"name":"Budi"}`); rec.Code != 200 {
		t.Fatalf("reactivate = %d", rec.Code)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", fmt.Sprintf(`{"username":"budi","password":%q}`, newPass)); rec.Code != 200 {
		t.Fatalf("login after reactivate = %d", rec.Code)
	}
	if rec := doRequest(t, h, "PATCH", "/api/v1/admin/users/NOPE", admin, `{"active":false}`); rec.Code != 404 {
		t.Fatalf("missing user = %d", rec.Code)
	}
	if rec := doRequest(t, h, "PATCH", "/api/v1/admin/users/u1", admin, `{}`); rec.Code != 400 {
		t.Fatalf("empty patch = %d", rec.Code)
	}
}

func TestAdminCannotLockOutSelfOrRemoveLastAdmin(t *testing.T) {
	h, pool, admin, _ := qrisFixture(t)
	var adminID string
	pool.QueryRow(t.Context(), `select id from staff_users where role='admin' limit 1`).Scan(&adminID)
	for _, body := range []string{`{"active":false}`, `{"role":"cashier"}`} {
		if rec := doRequest(t, h, "PATCH", "/api/v1/admin/users/"+adminID, admin, body); rec.Code != 409 || !strings.Contains(rec.Body.String(), "SELF_LOCKOUT") {
			t.Fatalf("self %s = %d %s", body, rec.Code, rec.Body.String())
		}
	}
	// two admins try to remove each other at the same moment: one must lose
	doRequest(t, h, "POST", "/api/v1/admin/users", admin, createUserBody("a2", "admin2", "admin"))
	a2 := decodeToken(t, doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", fmt.Sprintf(`{"username":"admin2","password":%q}`, newPass)).Body.Bytes())
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, c := range []struct{ token, target string }{{admin, "a2"}, {a2, adminID}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = doRequest(t, h, "PATCH", "/api/v1/admin/users/"+c.target, c.token, `{"active":false}`).Code
		}()
	}
	wg.Wait()
	if n := count(t, pool, `select count(*) from staff_users where role='admin' and active`); n < 1 {
		t.Fatalf("no active admin left, codes %v", codes)
	}
	if codes[0] == 200 && codes[1] == 200 {
		t.Fatalf("both removals succeeded %v", codes)
	}
}

func TestResetPasswordLogsOutOldHolderAndLiftsLockout(t *testing.T) {
	h, pool, admin, _ := qrisFixture(t)
	doRequest(t, h, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "budi", "cashier"))
	old := decodeToken(t, doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", fmt.Sprintf(`{"username":"budi","password":%q}`, newPass)).Body.Bytes())
	for i := 0; i < 6; i++ {
		doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", `{"username":"budi","password":"salah-salah"}`)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/admin/users/u1/reset-password", admin, `{"password":"short"}`); rec.Code != 400 {
		t.Fatalf("short reset = %d", rec.Code)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/admin/users/u1/reset-password", admin, `{"password":"sandi-ketiga-ok"}`); rec.Code != 204 {
		t.Fatalf("reset = %d", rec.Code)
	}
	if rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions", old, ""); rec.Code != 401 {
		t.Fatalf("old token after reset = %d", rec.Code)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", fmt.Sprintf(`{"username":"budi","password":%q}`, newPass)); rec.Code == 200 {
		t.Fatal("old password still works")
	}
	if rec := doRequest(t, h, "POST", "/api/v1/staff/auth/login", "", `{"username":"budi","password":"sandi-ketiga-ok"}`); rec.Code != 200 {
		t.Fatalf("new password = %d", rec.Code)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/admin/users/NOPE/reset-password", admin, `{"password":"sandi-ketiga-ok"}`); rec.Code != 404 {
		t.Fatalf("missing = %d", rec.Code)
	}
	if n := count(t, pool, `select count(*) from audit_log where entity_type='user' and metadata::text like '%sandi%'`); n != 0 {
		t.Fatal("password in audit")
	}
}

func TestSessionHistoryPagesWithSignedCursor(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	for i := 0; i < 5; i++ {
		if _, err := pool.Exec(t.Context(), `insert into operational_sessions(id,status,cash_account_id,physical_amount_rp,opened_at,closed_at,opened_by,closed_by,version)
			select $1::text,'closed','drawer',0,now()-($2::int+1)*interval '1 day',now()-($2::int)*interval '1 day',u.id,u.id,2 from staff_users u where u.role='admin' limit 1`, fmt.Sprintf("old%d", i), i); err != nil {
			t.Fatal(err)
		}
	}
	type page struct {
		Data struct {
			Sessions []struct {
				ID       string `json:"session_id"`
				OpenedBy string `json:"opened_by"`
			} `json:"sessions"`
			Next *string `json:"next_cursor"`
		} `json:"data"`
	}
	var seen []string
	cursor := ""
	for {
		rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions?limit=2"+cursor, admin, "")
		var p page
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &p) != nil {
			t.Fatalf("page = %d %s", rec.Code, rec.Body.String())
		}
		for _, s := range p.Data.Sessions {
			seen = append(seen, s.ID)
		}
		if p.Data.Next == nil {
			break
		}
		cursor = "&cursor=" + *p.Data.Next
		if len(seen) > 20 {
			t.Fatal("paging does not end")
		}
	}
	if len(seen) != 6 || seen[0] != "qa-gate" {
		t.Fatalf("seen = %v, want 6 newest first", seen)
	}
	uniq := map[string]bool{}
	for _, id := range seen {
		uniq[id] = true
	}
	if len(uniq) != 6 {
		t.Fatalf("duplicates across pages: %v", seen)
	}
	rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions", admin, "")
	if !strings.Contains(rec.Body.String(), "opened_by") {
		t.Fatal("admin must see who opened the shift")
	}
	rec = doRequest(t, h, "GET", "/api/v1/staff/operational-sessions", cashier, "")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "opened_by") || strings.Contains(rec.Body.String(), "closed_by") {
		t.Fatalf("cashier view = %d %s", rec.Code, rec.Body.String())
	}
	for _, q := range []string{"?cursor=abc", "?cursor=YQ.YQ", "?limit=0", "?limit=101", "?limit=x"} {
		if rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions"+q, admin, ""); rec.Code != 400 {
			t.Errorf("%s = %d", q, rec.Code)
		}
	}
	// a tampered cursor must not be accepted
	rec = doRequest(t, h, "GET", "/api/v1/staff/operational-sessions?limit=1", admin, "")
	var p page
	json.Unmarshal(rec.Body.Bytes(), &p)
	forged := "x" + *p.Data.Next
	if rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions?cursor="+forged, admin, ""); rec.Code != 400 {
		t.Fatalf("forged cursor = %d", rec.Code)
	}
	if rec := doRequest(t, h, "GET", "/api/v1/staff/operational-sessions", "", ""); rec.Code != 401 {
		t.Fatalf("anonymous = %d", rec.Code)
	}
}
