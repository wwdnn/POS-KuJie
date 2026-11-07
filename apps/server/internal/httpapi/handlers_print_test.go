package httpapi

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

func printPush(t *testing.T, h http.Handler, token, typ, id string, payload string) string {
	t.Helper()
	body := fmt.Sprintf(`{"actions":[{"action_id":%q,"type":%q,"device_sequence":1,"occurred_at":"2026-11-05T02:05:00Z","payload":%s}]}`, id, typ, payload)
	res := p6Push(t, h, token, body)
	if len(res) != 1 {
		t.Fatalf("results = %v", res)
	}
	out, _ := res[0]["outcome"].(string)
	return out
}

func printJob(id, order, kind string) string {
	o := ""
	if order != "" {
		o = fmt.Sprintf(`"order_id":%q,`, order)
	}
	return fmt.Sprintf(`{%s"kind":%q,"payload":{"lines":["2x Kopi"],"code":"A1"},"printer_address":"AA:BB"}`, o, kind)
}

func printAttempt(job, state string, extra string) string {
	return fmt.Sprintf(`{"job_id":%q,"state":%q,"occurred_at":"2026-11-05T02:06:00Z"%s}`, job, state, extra)
}

func TestPrintJobLifecycleLeavesOrderUntouched(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	before, _, _, _, _, _ := orderRow(t, pool, "q1")
	var versionBefore int
	pool.QueryRow(t.Context(), `select version from orders where id='q1'`).Scan(&versionBefore)

	if got := printPush(t, h, cashier, "print.record_job", "j1", printJob("j1", "q1", "kitchen_ticket")); got != "accepted" {
		t.Fatalf("job = %s", got)
	}
	steps := []struct{ id, state, extra, want string }{
		{"a1", "failed", `,"error":"socket closed"`, "accepted"},
		{"a2", "unknown", `,"error":"write cut"`, "accepted"},
		{"a3", "success", ``, "accepted"},
		{"a4", "success", ``, "conflict"}, // job already finished
	}
	for _, s := range steps {
		if got := printPush(t, h, cashier, "print.record_attempt", s.id, printAttempt("j1", s.state, s.extra)); got != s.want {
			t.Fatalf("attempt %s = %s, want %s", s.id, got, s.want)
		}
	}
	if n := count(t, pool, `select count(*) from print_attempts where job_id='j1'`); n != 3 {
		t.Fatalf("attempts = %d", n)
	}
	status := ""
	pool.QueryRow(t.Context(), `select state from print_attempts where job_id='j1' order by recorded_at desc,id desc limit 1`).Scan(&status)
	if status != "success" {
		t.Fatalf("latest = %s", status)
	}
	// Printing must not move the order, payment, or work.
	after, _, _, _, _, _ := orderRow(t, pool, "q1")
	var versionAfter int
	pool.QueryRow(t.Context(), `select version from orders where id='q1'`).Scan(&versionAfter)
	if after != before || versionAfter != versionBefore {
		t.Fatalf("print changed the order: %s v%d -> %s v%d", before, versionBefore, after, versionAfter)
	}
	if n := count(t, pool, `select count(*) from audit_log where entity_type='print'`); n != 4 {
		t.Fatalf("audit rows = %d, want 4 (1 job + 3 attempts)", n)
	}
	if n := count(t, pool, `select count(*) from change_log where entity_type='print'`); n != 4 {
		t.Fatalf("change feed rows = %d", n)
	}
	var code string
	pool.QueryRow(t.Context(), `select code from orders where id='q1'`).Scan(&code)
	rec := doRequest(t, h, "GET", "/api/v1/staff/orders/q1/print-jobs", cashier, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"status":"success"`) || !strings.Contains(rec.Body.String(), "socket closed") {
		t.Fatalf("history = %d %s", rec.Code, rec.Body.String())
	}
}

func TestPrintResendIsDuplicateAndChangedContentIsRejected(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	printPush(t, h, cashier, "print.record_job", "j1", printJob("j1", "q1", "receipt"))
	if got := printPush(t, h, cashier, "print.record_job", "j1", printJob("j1", "q1", "receipt")); got != "duplicate" {
		t.Fatalf("resent job = %s", got)
	}
	if got := printPush(t, h, cashier, "print.record_job", "j1", strings.Replace(printJob("j1", "q1", "receipt"), "2x Kopi", "9x Kopi", 1)); got != "rejected" {
		t.Fatalf("job id reused with other content = %s", got)
	}
	printPush(t, h, cashier, "print.record_attempt", "a1", printAttempt("j1", "failed", `,"error":"x"`))
	if got := printPush(t, h, cashier, "print.record_attempt", "a1", printAttempt("j1", "failed", `,"error":"x"`)); got != "duplicate" {
		t.Fatalf("resent attempt = %s", got)
	}
	if got := printPush(t, h, cashier, "print.record_attempt", "a1", printAttempt("j1", "success", ``)); got != "rejected" {
		t.Fatalf("attempt id reused with other state = %s", got)
	}
	if count(t, pool, `select count(*) from print_jobs`) != 1 || count(t, pool, `select count(*) from print_attempts`) != 1 {
		t.Fatal("resend created extra rows")
	}
}

func TestPrintValidation(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	printPush(t, h, cashier, "print.record_job", "root", printJob("root", "q1", "kitchen_ticket"))
	printPush(t, h, cashier, "print.record_job", "other", printJob("other", "q1", "receipt"))
	cases := []struct{ name, typ, id, payload string }{
		{"unknown order", "print.record_job", "x1", printJob("x1", "NOPE", "receipt")},
		{"bad kind", "print.record_job", "x2", printJob("x2", "q1", "poster")},
		{"test with order", "print.record_job", "x3", printJob("x3", "q1", "test")},
		{"ticket without order", "print.record_job", "x4", printJob("x4", "", "receipt")},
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
		if got := printPush(t, h, cashier, tc.typ, tc.id, tc.payload); got == "accepted" || got == "duplicate" {
			t.Errorf("%s = %s, want refused", tc.name, got)
		}
	}
	if n := count(t, pool, `select count(*) from print_jobs`); n != 2 {
		t.Fatalf("jobs = %d, refused records were stored", n)
	}
	if n := count(t, pool, `select count(*) from print_attempts`); n != 0 {
		t.Fatalf("attempts = %d", n)
	}
}

func TestManualAndReprintLinkToOriginalJob(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	printPush(t, h, cashier, "print.record_job", "root", printJob("root", "q1", "kitchen_ticket"))
	printPush(t, h, cashier, "print.record_attempt", "a1", printAttempt("root", "unknown", `,"error":"cut"`))
	// reprint after unknown: a new job, same order, links to the root
	if got := printPush(t, h, admin, "print.record_job", "re1", `{"order_id":"q1","kind":"kitchen_ticket","payload":{"label":"CETAK ULANG"},"original_job_id":"root"}`); got != "accepted" {
		t.Fatalf("reprint = %s", got)
	}
	// a reprint of a reprint is refused, history stays one level deep
	if got := printPush(t, h, cashier, "print.record_job", "re2", `{"order_id":"q1","kind":"kitchen_ticket","payload":{},"original_job_id":"re1"}`); got == "accepted" {
		t.Fatal("reprint of a reprint accepted")
	}
	if got := printPush(t, h, cashier, "print.record_attempt", "a2", printAttempt("re1", "manual", `,"reason":"printer mati","recipient":"dapur"`)); got != "accepted" {
		t.Fatalf("manual = %s", got)
	}
	if got := printPush(t, h, cashier, "print.record_attempt", "a3", printAttempt("re1", "failed", ``)); got != "conflict" {
		t.Fatalf("attempt after manual = %s", got)
	}
	var orig string
	pool.QueryRow(t.Context(), `select original_job_id from print_jobs where id='re1'`).Scan(&orig)
	if orig != "root" {
		t.Fatalf("original = %q", orig)
	}
	// unknown stays open: nothing retried it
	if n := count(t, pool, `select count(*) from print_attempts where job_id='root'`); n != 1 {
		t.Fatalf("root attempts = %d", n)
	}
	if _, err := pool.Exec(t.Context(), `update print_attempts set state='success' where id='a1'`); err == nil {
		t.Fatal("attempt rewritten, audit must be append only")
	}
	if _, err := pool.Exec(t.Context(), `delete from print_attempts where id='a1'`); err == nil {
		t.Fatal("attempt deleted")
	}
}

func TestTestPrintBelongsToNoOrder(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	if got := printPush(t, h, cashier, "print.record_job", "t1", `{"kind":"test","payload":{"text":"hello"}}`); got != "accepted" {
		t.Fatalf("test print = %s", got)
	}
	if got := printPush(t, h, cashier, "print.record_attempt", "ta", printAttempt("t1", "success", ``)); got != "accepted" {
		t.Fatalf("test result = %s", got)
	}
	if n := count(t, pool, `select count(*) from orders`); n != 0 {
		t.Fatal("test print touched orders")
	}
}

func TestPrintAccessAndCapabilityFlag(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	for _, token := range []string{admin, cashier} {
		if got := printPush(t, h, token, "print.record_job", "j-"+token[:6], printJob("j-"+token[:6], "q1", "receipt")); got != "accepted" {
			t.Fatalf("role cannot record print: %s", got)
		}
	}
	var actor string
	pool.QueryRow(t.Context(), `select created_by from print_jobs where id=$1`, "j-"+cashier[:6]).Scan(&actor)
	var cashierID string
	pool.QueryRow(t.Context(), `select id from staff_users where role='cashier' limit 1`).Scan(&cashierID)
	if actor != cashierID {
		t.Fatalf("actor = %q, must be the logged in user", actor)
	}
	rec := doRequest(t, h, "POST", "/api/v1/sync/push", "", `{"actions":[]}`)
	if rec.Code != 401 {
		t.Fatalf("anonymous push = %d", rec.Code)
	}
	if rec := doRequest(t, h, "GET", "/api/v1/staff/orders/q1/print-jobs", "", ""); rec.Code != 401 {
		t.Fatalf("anonymous history = %d", rec.Code)
	}
	t.Setenv("PRINT_AUDIT_ENABLED", "false")
	off := rebuild(t, pool)
	cashier2 := loginAs(t, off, "cashier")
	if got := printPush(t, off, cashier2, "print.record_job", "j-new", printJob("j-new", "q1", "receipt")); got != "rejected" {
		t.Fatalf("new record with flag off = %s", got)
	}
	if rec := doRequest(t, off, "GET", "/api/v1/staff/orders/q1/print-jobs", cashier2, ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "j-"+cashier[:6]) {
		t.Fatalf("old audit unreadable with flag off: %d", rec.Code)
	}
}

func TestConcurrentAttemptsOnOneJobNeverRewriteAFinishedJob(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("q1", qrisSaleTotal))
	printPush(t, h, cashier, "print.record_job", "root", printJob("root", "q1", "receipt"))
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			state := "success"
			if i%2 == 1 {
				state = "failed"
			}
			printPush(t, h, cashier, "print.record_attempt", fmt.Sprintf("c%d", i), printAttempt("root", state, ""))
		}()
	}
	wg.Wait()
	// success ends the job, so no attempt may sit after the first success
	if n := count(t, pool, `select count(*) from print_attempts a where a.job_id='root' and exists (select 1 from print_attempts b where b.job_id='root' and b.state='success' and (b.recorded_at, b.id) < (a.recorded_at, a.id))`); n != 0 {
		t.Fatalf("%d attempts recorded after the job finished", n)
	}
	if n := count(t, pool, `select count(*) from print_attempts where job_id='root' and state='success'`); n != 1 {
		t.Fatalf("successes = %d", n)
	}
}
