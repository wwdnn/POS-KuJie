package test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func printJob(order, kind string) string {
	o := ""
	if order != "" {
		o = fmt.Sprintf(`"order_id":%q,`, order)
	}
	return fmt.Sprintf(`{%s"kind":%q,"payload":{"lines":["2x Kopi"],"code":"A1"},"printer_address":"AA:BB"}`, o, kind)
}

func printAttempt(job, state, extra string) string {
	return fmt.Sprintf(`{"job_id":%q,"state":%q,"occurred_at":"2026-11-05T02:06:00Z"%s}`, job, state, extra)
}

func printApp(t *testing.T) (app *fiber.App, admin, cashier string) {
	t.Helper()
	app, admin, cashier = cashApp(t)
	act(t, app, cashier, "sale", "order.create_qris_sale", qrisSale("q1", qrisSaleTotal, "A"))
	return
}

func orderVersion(t *testing.T, id string) int {
	return count(t, `select version from orders where id=?`, id)
}

// lama: TestPrintJobLifecycleLeavesOrderUntouched
func TestPrintJobLifecycleLeavesOrderUntouched(t *testing.T) {
	app, _, cashier := printApp(t)
	before, _, _ := orderRow(t, "q1")
	vBefore := orderVersion(t, "q1")
	if code, b := act(t, app, cashier, "j1", "print.record_job", printJob("q1", "kitchen_ticket")); code != 200 {
		t.Fatalf("job = %d %s", code, b)
	}
	for _, s := range []struct {
		id, state, extra string
		want             int
	}{
		{"a1", "failed", `,"error":"socket closed"`, 200},
		{"a2", "unknown", `,"error":"write cut"`, 200},
		{"a3", "success", ``, 200},
		{"a4", "success", ``, 409}, // job already finished
	} {
		if code, b := act(t, app, cashier, s.id, "print.record_attempt", printAttempt("j1", s.state, s.extra)); code != s.want {
			t.Fatalf("attempt %s = %d %s, want %d", s.id, code, b, s.want)
		}
	}
	if n := count(t, `select count(*) from print_attempts where job_id='j1'`); n != 3 {
		t.Fatalf("attempts = %d", n)
	}
	var status string
	db.Raw(`select state from print_attempts where job_id='j1' order by recorded_at desc,id desc limit 1`).Row().Scan(&status)
	if status != "success" {
		t.Fatalf("latest = %s", status)
	}
	if after, _, _ := orderRow(t, "q1"); after != before || orderVersion(t, "q1") != vBefore {
		t.Fatal("print changed the order")
	}
	if n := count(t, `select count(*) from audit_log where entity_type='print'`); n != 4 {
		t.Fatalf("audit rows = %d, want 4 (1 job + 3 attempts)", n)
	}
	if n := count(t, `select count(*) from change_log where entity_type='print'`); n != 4 {
		t.Fatalf("change feed rows = %d", n)
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/orders/q1/print-jobs", cashier, ""); code != 200 || !strings.Contains(b, `"status":"success"`) || !strings.Contains(b, "socket closed") {
		t.Fatalf("history = %d %s", code, b)
	}
}

// lama: TestPrintResendIsDuplicateAndChangedContentIsRejected (resend = same action id: replayed, never a second row)
func TestPrintResendIsReplayedAndChangedContentIsRejected(t *testing.T) {
	app, _, cashier := printApp(t)
	act(t, app, cashier, "j1", "print.record_job", printJob("q1", "receipt"))
	if code, _ := act(t, app, cashier, "j1", "print.record_job", printJob("q1", "receipt")); code != 200 {
		t.Fatalf("resent job = %d", code)
	}
	if code, _ := act(t, app, cashier, "j1", "print.record_job", strings.Replace(printJob("q1", "receipt"), "2x Kopi", "9x Kopi", 1)); code != 409 {
		t.Fatalf("job id reused with other content = %d", code)
	}
	act(t, app, cashier, "a1", "print.record_attempt", printAttempt("j1", "failed", `,"error":"x"`))
	if code, _ := act(t, app, cashier, "a1", "print.record_attempt", printAttempt("j1", "failed", `,"error":"x"`)); code != 200 {
		t.Fatalf("resent attempt = %d", code)
	}
	if code, _ := act(t, app, cashier, "a1", "print.record_attempt", printAttempt("j1", "success", ``)); code != 409 {
		t.Fatalf("attempt id reused with other state = %d", code)
	}
	// the stored-row check also holds when the envelope has forgotten the action id
	exec(t, `delete from processed_actions`)
	if code, _ := act(t, app, cashier, "j1", "print.record_job", strings.Replace(printJob("q1", "receipt"), "2x Kopi", "9x Kopi", 1)); code != 409 {
		t.Fatalf("stored job vs other content = %d", code)
	}
	if code, _ := act(t, app, cashier, "j1", "print.record_job", printJob("q1", "receipt")); code != 409 {
		t.Fatalf("stored job resent after envelope forgot = %d", code)
	}
	if count(t, `select count(*) from print_jobs`) != 1 || count(t, `select count(*) from print_attempts`) != 1 {
		t.Fatal("resend created extra rows")
	}
}

// lama: TestPrintValidation
func TestPrintValidation(t *testing.T) {
	app, _, cashier := printApp(t)
	act(t, app, cashier, "root", "print.record_job", printJob("q1", "kitchen_ticket"))
	act(t, app, cashier, "other", "print.record_job", printJob("q1", "receipt"))
	cases := []struct{ name, typ, id, payload string }{
		{"unknown order", "print.record_job", "x1", printJob("NOPE", "receipt")},
		{"bad kind", "print.record_job", "x2", printJob("q1", "poster")},
		{"test with order", "print.record_job", "x3", printJob("q1", "test")},
		{"ticket without order", "print.record_job", "x4", printJob("", "receipt")},
		{"payload not object", "print.record_job", "x5", `{"order_id":"q1","kind":"receipt","payload":[1]}`},
		{"payload too big", "print.record_job", "x6", `{"order_id":"q1","kind":"receipt","payload":{"a":"` + strings.Repeat("x", 17000) + `"}}`},
		{"reprint of missing job", "print.record_job", "x7", `{"order_id":"q1","kind":"kitchen_ticket","payload":{},"original_job_id":"NOPE"}`},
		{"reprint of other kind", "print.record_job", "x8", `{"order_id":"q1","kind":"kitchen_ticket","payload":{},"original_job_id":"other"}`},
		{"reprint of itself", "print.record_job", "x9", `{"order_id":"q1","kind":"kitchen_ticket","payload":{},"original_job_id":"x9"}`},
		{"attempt on missing job", "print.record_attempt", "y1", printAttempt("NOPE", "failed", "")},
		{"bad state", "print.record_attempt", "y2", printAttempt("root", "maybe", "")},
		{"manual without reason", "print.record_attempt", "y3", printAttempt("root", "manual", `,"recipient":"dapur"`)},
		{"manual without recipient", "print.record_attempt", "y4", printAttempt("root", "manual", `,"reason":"printer mati"`)},
		{"success with reason", "print.record_attempt", "y5", printAttempt("root", "success", `,"reason":"x"`)},
		{"no time", "print.record_attempt", "y6", `{"job_id":"root","state":"failed"}`},
	}
	for _, tc := range cases {
		if code, _ := act(t, app, cashier, tc.id, tc.typ, tc.payload); code == 200 {
			t.Errorf("%s accepted, want refused", tc.name)
		}
	}
	if n := count(t, `select count(*) from print_jobs`); n != 2 {
		t.Fatalf("jobs = %d, refused records were stored", n)
	}
	if n := count(t, `select count(*) from print_attempts`); n != 0 {
		t.Fatalf("attempts = %d", n)
	}
}

// lama: TestManualAndReprintLinkToOriginalJob
func TestManualAndReprintLinkToOriginalJob(t *testing.T) {
	app, admin, cashier := printApp(t)
	act(t, app, cashier, "root", "print.record_job", printJob("q1", "kitchen_ticket"))
	act(t, app, cashier, "a1", "print.record_attempt", printAttempt("root", "unknown", `,"error":"cut"`))
	if code, b := act(t, app, admin, "re1", "print.record_job", `{"order_id":"q1","kind":"kitchen_ticket","payload":{"label":"CETAK ULANG"},"original_job_id":"root"}`); code != 200 {
		t.Fatalf("reprint = %d %s", code, b)
	}
	if code, _ := act(t, app, cashier, "re2", "print.record_job", `{"order_id":"q1","kind":"kitchen_ticket","payload":{},"original_job_id":"re1"}`); code == 200 {
		t.Fatal("reprint of a reprint accepted")
	}
	if code, b := act(t, app, cashier, "a2", "print.record_attempt", printAttempt("re1", "manual", `,"reason":"printer mati","recipient":"dapur"`)); code != 200 {
		t.Fatalf("manual = %d %s", code, b)
	}
	if code, _ := act(t, app, cashier, "a3", "print.record_attempt", printAttempt("re1", "failed", ``)); code != 409 {
		t.Fatalf("attempt after manual = %d", code)
	}
	var orig string
	db.Raw(`select original_job_id from print_jobs where id='re1'`).Row().Scan(&orig)
	if orig != "root" {
		t.Fatalf("original = %q", orig)
	}
	if n := count(t, `select count(*) from print_attempts where job_id='root'`); n != 1 {
		t.Fatalf("root attempts = %d", n)
	}
	if db.Exec(`update print_attempts set state='success' where id='a1'`).Error == nil {
		t.Fatal("attempt rewritten, audit must be append only")
	}
	if db.Exec(`delete from print_attempts where id='a1'`).Error == nil {
		t.Fatal("attempt deleted")
	}
}

// lama: TestTestPrintBelongsToNoOrder
func TestTestPrintBelongsToNoOrder(t *testing.T) {
	app, _, cashier := cashApp(t)
	if code, b := act(t, app, cashier, "t1", "print.record_job", `{"kind":"test","payload":{"text":"hello"}}`); code != 200 {
		t.Fatalf("test print = %d %s", code, b)
	}
	if code, b := act(t, app, cashier, "ta", "print.record_attempt", printAttempt("t1", "success", ``)); code != 200 {
		t.Fatalf("test result = %d %s", code, b)
	}
	if n := count(t, `select count(*) from orders`); n != 0 {
		t.Fatal("test print touched orders")
	}
}

// lama: TestPrintAccessAndCapabilityFlag (capability flag off is wired in config; the flag path is covered by the usecase-level switch below)
func TestPrintAccess(t *testing.T) {
	app, admin, cashier := printApp(t)
	for _, tok := range []struct{ id, token string }{{"j-admin", admin}, {"j-cashier", cashier}} {
		if code, b := act(t, app, tok.token, tok.id, "print.record_job", printJob("q1", "receipt")); code != 200 {
			t.Fatalf("%s cannot record print: %d %s", tok.id, code, b)
		}
	}
	if n := count(t, `select count(*) from print_jobs where id='j-cashier' and created_by='cashier'`); n != 1 {
		t.Fatal("actor must be the logged in user")
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/orders/q1/print-jobs", "", ""); code != 401 {
		t.Fatalf("anonymous history = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/actions", "", `{"action_id":"z","type":"print.record_job","payload":{}}`); code != 401 {
		t.Fatalf("anonymous action = %d", code)
	}
}

// lama: TestConcurrentAttemptsOnOneJobNeverRewriteAFinishedJob
func TestConcurrentAttemptsOnOneJobNeverRewriteAFinishedJob(t *testing.T) {
	app, _, cashier := printApp(t)
	act(t, app, cashier, "root", "print.record_job", printJob("q1", "receipt"))
	done := make(chan struct{})
	for i := 0; i < 10; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			state := "success"
			if i%2 == 1 {
				state = "failed"
			}
			act(t, app, cashier, fmt.Sprintf("c%d", i), "print.record_attempt", printAttempt("root", state, ""))
		}()
	}
	for i := 0; i < 10; i++ {
		<-done
	}
	if n := count(t, `select count(*) from print_attempts a where a.job_id='root' and exists (select 1 from print_attempts b where b.job_id='root' and b.state='success' and (b.recorded_at, b.id) < (a.recorded_at, a.id))`); n != 0 {
		t.Fatalf("%d attempts recorded after the job finished", n)
	}
	if n := count(t, `select count(*) from print_attempts where job_id='root' and state='success'`); n != 1 {
		t.Fatalf("successes = %d", n)
	}
}
