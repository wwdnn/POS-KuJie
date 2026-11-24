package test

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
	app := newApp(t)
	admin, cashier := loginAsBoth(t, app)
	if code, _ := do(t, app, "POST", "/api/v1/admin/users", cashier, createUserBody("u1", "budi", "cashier")); code != 403 {
		t.Fatalf("cashier create = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/admin/users", "", createUserBody("u1", "budi", "cashier")); code != 401 {
		t.Fatalf("anonymous create = %d", code)
	}
	code, body := do(t, app, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "budi", "cashier"))
	if code != 201 || strings.Contains(body, newPass) || strings.Contains(body, "$2a$") {
		t.Fatalf("create = %d %s", code, body)
	}
	if code, body := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("budi", newPass)); code != 200 {
		t.Fatalf("new user login = %d %s", code, body)
	}
	// resend of the same request is the same answer, not a second user
	if code, body := do(t, app, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "budi", "cashier")); code != 200 {
		t.Fatalf("resend = %d %s", code, body)
	}
	if code, _ := do(t, app, "POST", "/api/v1/admin/users", admin, createUserBody("u2", "budi", "cashier")); code != 409 {
		t.Fatalf("duplicate username = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "lain", "cashier")); code != 409 {
		t.Fatalf("id reused = %d", code)
	}
	if n := count(t, `select count(*) from staff_users where username in ('budi','lain')`); n != 1 {
		t.Fatalf("users = %d", n)
	}
	// nothing the admin typed may leak into the audit trail
	if n := count(t, `select count(*) from audit_log where entity_type='user' and (metadata::text like '%'||?||'%' or reason like '%'||?||'%')`, newPass, newPass); n != 0 {
		t.Fatal("password reached the audit log")
	}
	if n := count(t, `select count(*) from audit_log where action='user.create' and entity_id='u1'`); n != 1 {
		t.Fatalf("audit rows = %d", n)
	}
	for name, b := range map[string]string{
		"short password": `{"user_id":"x","username":"abcd","name":"N","role":"cashier","password":"short"}`,
		"long password":  `{"user_id":"x","username":"abcd","name":"N","role":"cashier","password":"` + strings.Repeat("a", 73) + `"}`,
		"bad role":       `{"user_id":"x","username":"abcd","name":"N","role":"owner","password":"` + newPass + `"}`,
		"bad username":   `{"user_id":"x","username":"A B","name":"N","role":"cashier","password":"` + newPass + `"}`,
		"no name":        `{"user_id":"x","username":"abcd","name":"","role":"cashier","password":"` + newPass + `"}`,
		"unknown field":  `{"user_id":"x","username":"abcd","name":"N","role":"cashier","password":"` + newPass + `","active":false}`,
	} {
		if code, _ := do(t, app, "POST", "/api/v1/admin/users", admin, b); code != 400 {
			t.Errorf("%s = %d", name, code)
		}
	}
	code, list := do(t, app, "GET", "/api/v1/admin/users", admin, "")
	if code != 200 || !strings.Contains(list, `"budi"`) || strings.Contains(list, "password") || strings.Contains(list, "$2a$") {
		t.Fatalf("list = %d %s", code, list)
	}
	if code, _ := do(t, app, "GET", "/api/v1/admin/users", cashier, ""); code != 403 {
		t.Fatalf("cashier list = %d", code)
	}
}

func TestDeactivateEndsSessionsAndBlocksLogin(t *testing.T) {
	app := newApp(t)
	admin := login(t, app, "admin")
	do(t, app, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "budi", "cashier"))
	_, lb := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("budi", newPass))
	tok := tokenOf(t, lb)
	if code, _ := do(t, app, "GET", "/api/v1/staff/operational-sessions", tok, ""); code != 200 {
		t.Fatalf("before = %d", code)
	}
	if code, body := do(t, app, "PATCH", "/api/v1/admin/users/u1", admin, `{"active":false}`); code != 200 {
		t.Fatalf("deactivate = %d %s", code, body)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/operational-sessions", tok, ""); code != 401 {
		t.Fatalf("old token after deactivate = %d, want 401", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("budi", newPass)); code == 200 {
		t.Fatal("deactivated user logged in")
	}
	if code, _ := do(t, app, "PATCH", "/api/v1/admin/users/u1", admin, `{"active":true,"name":"Budi"}`); code != 200 {
		t.Fatalf("reactivate = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("budi", newPass)); code != 200 {
		t.Fatalf("login after reactivate = %d", code)
	}
	if code, _ := do(t, app, "PATCH", "/api/v1/admin/users/NOPE", admin, `{"active":false}`); code != 404 {
		t.Fatalf("missing user = %d", code)
	}
	if code, _ := do(t, app, "PATCH", "/api/v1/admin/users/u1", admin, `{}`); code != 400 {
		t.Fatalf("empty patch = %d", code)
	}
}

func TestAdminCannotLockOutSelfOrRemoveLastAdmin(t *testing.T) {
	app := newApp(t)
	admin := login(t, app, "admin")
	for _, b := range []string{`{"active":false}`, `{"role":"cashier"}`} {
		if code, body := do(t, app, "PATCH", "/api/v1/admin/users/admin", admin, b); code != 409 || !strings.Contains(body, "SELF_LOCKOUT") {
			t.Fatalf("self %s = %d %s", b, code, body)
		}
	}
	// two admins try to remove each other at the same moment: one must lose
	do(t, app, "POST", "/api/v1/admin/users", admin, createUserBody("a2", "admin2", "admin"))
	_, lb := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("admin2", newPass))
	a2 := tokenOf(t, lb)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, c := range []struct{ token, target string }{{admin, "a2"}, {a2, "admin"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = do(t, app, "PATCH", "/api/v1/admin/users/"+c.target, c.token, `{"active":false}`)
		}()
	}
	wg.Wait()
	if n := count(t, `select count(*) from staff_users where role='admin' and active`); n < 1 {
		t.Fatalf("no active admin left, codes %v", codes)
	}
	if codes[0] == 200 && codes[1] == 200 {
		t.Fatalf("both removals succeeded %v", codes)
	}
}

func TestResetPasswordLogsOutOldHolderAndLiftsLockout(t *testing.T) {
	app := newApp(t)
	admin := login(t, app, "admin")
	do(t, app, "POST", "/api/v1/admin/users", admin, createUserBody("u1", "budi", "cashier"))
	_, lb := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("budi", newPass))
	old := tokenOf(t, lb)
	for i := 0; i < 6; i++ {
		do(t, app, "POST", "/api/v1/staff/auth/login", "", `{"username":"budi","password":"salah-salah"}`)
	}
	if code, _ := do(t, app, "POST", "/api/v1/admin/users/u1/reset-password", admin, `{"password":"short"}`); code != 400 {
		t.Fatalf("short reset = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/admin/users/u1/reset-password", admin, `{"password":"sandi-ketiga-ok"}`); code != 204 {
		t.Fatalf("reset = %d", code)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/operational-sessions", old, ""); code != 401 {
		t.Fatalf("old token after reset = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("budi", newPass)); code == 200 {
		t.Fatal("old password still works")
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/auth/login", "", `{"username":"budi","password":"sandi-ketiga-ok"}`); code != 200 {
		t.Fatalf("new password = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/admin/users/NOPE/reset-password", admin, `{"password":"sandi-ketiga-ok"}`); code != 404 {
		t.Fatalf("missing = %d", code)
	}
	if n := count(t, `select count(*) from audit_log where entity_type='user' and metadata::text like '%sandi%'`); n != 0 {
		t.Fatal("password in audit")
	}
}

func TestSessionHistoryPagesWithSignedCursor(t *testing.T) {
	app := newApp(t)
	admin, cashier := loginAsBoth(t, app)
	exec(t, `insert into operational_sessions(id,status,cash_account_id,opened_at,opened_by,version) values ('qa-gate','active_accepting','drawer',now(),'admin',1)`)
	for i := 0; i < 5; i++ {
		exec(t, `insert into operational_sessions(id,status,cash_account_id,physical_amount_rp,opened_at,closed_at,opened_by,closed_by,version)
			values (?,'closed','drawer',0,now()-(?::int+1)*interval '1 day',now()-?::int*interval '1 day','admin','admin',2)`, fmt.Sprintf("old%d", i), i, i)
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
		code, body := do(t, app, "GET", "/api/v1/staff/operational-sessions?limit=2"+cursor, admin, "")
		var p page
		if code != 200 || json.Unmarshal([]byte(body), &p) != nil {
			t.Fatalf("page = %d %s", code, body)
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
	if _, body := do(t, app, "GET", "/api/v1/staff/operational-sessions", admin, ""); !strings.Contains(body, "opened_by") {
		t.Fatal("admin must see who opened the shift")
	}
	if code, body := do(t, app, "GET", "/api/v1/staff/operational-sessions", cashier, ""); code != 200 || strings.Contains(body, "opened_by") || strings.Contains(body, "closed_by") {
		t.Fatalf("cashier view = %d %s", code, body)
	}
	for _, q := range []string{"?cursor=abc", "?cursor=YQ.YQ", "?limit=0", "?limit=101", "?limit=x"} {
		if code, _ := do(t, app, "GET", "/api/v1/staff/operational-sessions"+q, admin, ""); code != 400 {
			t.Errorf("%s = %d", q, code)
		}
	}
	_, body := do(t, app, "GET", "/api/v1/staff/operational-sessions?limit=1", admin, "")
	var p page
	json.Unmarshal([]byte(body), &p)
	if code, _ := do(t, app, "GET", "/api/v1/staff/operational-sessions?cursor=x"+*p.Data.Next, admin, ""); code != 400 {
		t.Fatalf("forged cursor = %d", code)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/operational-sessions", "", ""); code != 401 {
		t.Fatalf("anonymous = %d", code)
	}
}
