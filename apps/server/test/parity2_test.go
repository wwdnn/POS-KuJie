package test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/backup"
)

// Group 2 of the old httpapi tests (T109 B2) whose asserts had no equivalent in test/.
// Fixture: qaGate (table T1, C1, WG1, M1 = 22000, open shift "qa-gate") or orderApp (m1 = 25000, shift s1).

// lama: TestQRISSaleCustomerLabelValidation
func TestQRISSaleCustomerLabelTable(t *testing.T) {
	app, _, cashier := qaGate(t)
	for name, tc := range map[string]struct {
		label any
		want  int
	}{
		"missing":    {nil, 400},
		"empty":      {"", 400},
		"blank":      {"   ", 400},
		"61 chars":   {strings.Repeat("x", 61), 400},
		"60 chars":   {strings.Repeat("x", 60), 200},
		"trimmed ok": {"  Budi  ", 200},
		"esc":        {"Bu\x1bdi", 400},
		"newline":    {"Bu\ndi", 400},
		"tab":        {"Bu\tdi", 400},
		"nbsp only":  {"\u00a0\u00a0", 400},
		"emoji 60":   {strings.Repeat("🙂", 60), 200},
	} {
		p := qaSale("q-" + strings.ReplaceAll(name, " ", ""))
		if tc.label == nil {
			delete(p, "customer_label")
		} else {
			p["customer_label"] = tc.label
		}
		code, body := act1(t, app, cashier, "order.create_qris_sale", p)
		if code != tc.want || (tc.want == 400 && !strings.Contains(body, "INVALID_CUSTOMER_LABEL")) {
			t.Errorf("%s = %d %s, want %d", name, code, body, tc.want)
		}
	}
	var got string
	if err := db.Raw(`select customer_label from orders where id='q-trimmedok'`).Scan(&got).Error; err != nil || got != "Budi" {
		t.Fatalf("label = %q %v", got, err)
	}
	if n := count(t, `select count(*) from orders`); n != 3 {
		t.Fatalf("orders = %d, rejected labels must not create orders", n)
	}
}

// lama: TestCashSaleCustomerLabelStoredSearchedAndLegacyFallback
func TestCashSaleLabelSearchAndLegacyMissingFlag(t *testing.T) {
	app, _, cashier := qaGate(t)
	sale := func(id, label string) string {
		field := ""
		if label != "" {
			field = fmt.Sprintf(`"customer_label":%q,`, label)
		}
		out, _ := push(t, app, cashier, pushAction{ID: "a-" + id, Type: "order.record_cash_sale",
			Payload: fmt.Sprintf(`{%s"order_id":"%s","service_type":"takeaway","items":[{"item_id":"i1","menu_id":"M1","quantity":1}],"accepted_total_rp":24000,"cash_tendered_rp":50000}`, field, id)})
		return out["a-"+id]
	}
	if o := sale("new1", "Budi Santoso"); o != "accepted" {
		t.Fatalf("new1 = %s", o)
	}
	if o := sale("old1", ""); o != "accepted" { // outbox lama tanpa field: tidak ditolak
		t.Fatalf("legacy = %s", o)
	}
	if o := sale("bad1", strings.Repeat("x", 61)); o != "rejected" {
		t.Fatalf("61 chars = %s", o)
	}
	for q, want := range map[string]int{"budi": 1, "SANTOSO": 1, "nobody": 0} {
		_, b := do(t, app, "GET", "/api/v1/staff/transactions?q="+q, cashier, "")
		if n := len(dataOf(t, b)["items"].([]any)); n != want {
			t.Errorf("search %q = %d, want %d", q, n, want)
		}
	}
	_, b := do(t, app, "GET", "/api/v1/staff/orders?status=queued", cashier, "")
	seen := map[string]string{}
	for _, o := range dataOf(t, b)["items"].([]any) {
		m := o.(map[string]any)
		seen[fmt.Sprint(m["order_id"])] = fmt.Sprint(m["customer_label"])
		_, missing := m["customer_label_missing"]
		if m["source"] != "counter" || missing != (m["order_id"] == "old1") {
			t.Errorf("order json = %v", m)
		}
	}
	if seen["new1"] != "Budi Santoso" || seen["old1"] != "" || len(seen) != 2 {
		t.Fatalf("queue labels = %v", seen)
	}
}

// lama: TestQRISSaleRejectsStalePriceClosedShiftAndBadInput
func TestQRISSaleRejectsNotesOptionSoldOutAndStoppedOrders(t *testing.T) {
	app, admin, cashier := qaGate(t)
	line := func(id string, total int, item map[string]any) map[string]any {
		return map[string]any{"order_id": id, "customer_label": "Meja 1", "service_type": "dine_in", "accepted_total_rp": total, "items": []map[string]any{item}}
	}
	for name, tc := range map[string]struct {
		p    map[string]any
		want int
	}{
		"stale price":    {qaSale("q-a"), 0},
		"empty cart":     {map[string]any{"order_id": "q-b", "customer_label": "Meja 1", "service_type": "dine_in", "accepted_total_rp": 0, "items": []any{}}, 400},
		"zero quantity":  {line("q-c", 0, map[string]any{"menu_id": "M1", "quantity": 0}), 400},
		"unknown menu":   {line("q-d", 1, map[string]any{"menu_id": "NOPE", "quantity": 1}), 409},
		"long notes":     {line("q-e", 22000, map[string]any{"menu_id": "M1", "quantity": 1, "notes": strings.Repeat("x", 501)}), 400},
		"unknown option": {line("q-f", 22000, map[string]any{"menu_id": "M1", "quantity": 1, "option_ids": []string{"NOPE"}}), 409},
	} {
		if name == "stale price" {
			tc.p["accepted_total_rp"] = qaTotal - 1000
			tc.want = 409
		}
		if code, body := act1(t, app, cashier, "order.create_qris_sale", tc.p); code != tc.want {
			t.Errorf("%s = %d %s, want %d", name, code, body, tc.want)
		}
	}
	if n := count(t, `select count(*) from orders`); n != 0 {
		t.Fatalf("%d orders written by rejected requests", n)
	}
	if code, b := act1(t, app, admin, "menu.set_availability", map[string]any{"menu_id": "M1", "available": false, "expected_version": 1}); code != 200 {
		t.Fatalf("set availability = %d %s", code, b)
	}
	if code, _ := act1(t, app, cashier, "order.create_qris_sale", qaSale("q-g")); code != 409 {
		t.Errorf("sold out menu = %d", code)
	}
	if code, b := act1(t, app, admin, "session.stop_orders", map[string]any{"session_id": "qa-gate", "expected_version": 1}); code != 200 {
		t.Fatalf("stop orders = %d %s", code, b)
	}
	if code, _ := act1(t, app, cashier, "order.create_qris_sale", qaSale("q-h")); code != 409 {
		t.Errorf("sale after orders stopped = %d", code)
	}
}

// webOrderClaim places and claims one guest order; it returns an error instead of failing from a goroutine.
func webOrderClaim(t *testing.T, app *fiber.App, table, id string) error {
	s, res := openCustomer(t, app, fmt.Sprintf(`{"table_id":%q}`, table))
	if res.StatusCode != 200 || s.cookie == nil {
		return fmt.Errorf("session %s: %d", table, res.StatusCode)
	}
	body := fmt.Sprintf(`{"order_id":%q,"service_type":"dine_in","accepted_total_rp":22000,"items":[{"item_id":"x-%s","menu_id":"M1","quantity":1}]}`, id, id)
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", id, body); code != 201 {
		return fmt.Errorf("order %s: %d %s", id, code, b)
	}
	if code, b := claim(t, app, s, id); code != 200 {
		return fmt.Errorf("claim %s: %d %s", id, code, b)
	}
	return nil
}

// lama: TestLoad50OrdersIn2Seconds (same 2 s budget, one table and one guest per order)
func TestLoad50OrdersIn2Seconds(t *testing.T) {
	app, _, cashier := qaGate(t)
	for i := 0; i < 50; i++ {
		seedTable(t, fmt.Sprintf("TL%d", i))
	}
	start := time.Now()
	errs := make(chan error, 50)
	gate(50, func(i int) {
		if err := webOrderClaim(t, app, fmt.Sprintf("TL%d", i), fmt.Sprintf("ld%d", i)); err != nil {
			errs <- err
		}
	})
	close(errs)
	elapsed := time.Since(start)
	for e := range errs {
		t.Error(e)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("50 pesanan + claim: %v > 2s", elapsed)
	}
	t.Logf("50 pesanan + claim selesai dalam %v", elapsed)

	_, body := do(t, app, "GET", "/api/v1/staff/orders?status=awaiting_verification", cashier, "")
	if n := len(dataOf(t, body)["items"].([]any)); n < 50 {
		t.Fatalf("pesanan menunggu verifikasi: %d < 50", n)
	}
}

// lama: TestLoad100SyncIn30Seconds (same 30 s budget)
func TestLoad100SyncIn30Seconds(t *testing.T) {
	app, admin, _ := qaGate(t)
	if err := webOrderClaim(t, app, "T1", "ls1"); err != nil {
		t.Fatal(err)
	}
	verifyQRIS(t, app, admin, "ls1", "LOAD-SYNC-1", 0, 200)

	start := time.Now()
	errs := make(chan error, 100)
	gate(100, func(i int) {
		body := fmt.Sprintf(`{"actions":[{"action_id":"load-%d","type":"order.record_issue","device_sequence":%d,"occurred_at":%q,"payload":{"order_id":"ls1","note":"beban uji"}}]}`,
			i, i+1, time.Now().UTC().Format(time.RFC3339))
		if code, b := do(t, app, "POST", "/api/v1/sync/push", admin, body); code != 200 {
			errs <- fmt.Errorf("sync %d: %d %s", i, code, b)
		}
	})
	close(errs)
	elapsed := time.Since(start)
	for e := range errs {
		t.Error(e)
	}
	if elapsed > 30*time.Second {
		t.Fatalf("100 sync: %v > 30s", elapsed)
	}
	t.Logf("100 sync selesai dalam %v", elapsed)
}

// lama: TestLoadOrdersAndStaffActionsTogether (same 10 s deadlock guard, 5 s budget, gapless feed)
// NFR: order writes take the publication lock last while staff actions take it first.
func TestLoadOrdersAndStaffActionsTogether(t *testing.T) {
	app, admin, _ := qaGate(t)
	for i := 0; i < 30; i++ {
		seedTable(t, fmt.Sprintf("MX%d", i))
	}
	start := time.Now()
	errs := make(chan error, 60)
	done := make(chan struct{})
	go func() {
		gate(60, func(i int) {
			if i%2 == 0 {
				if err := webOrderClaim(t, app, fmt.Sprintf("MX%d", i/2), fmt.Sprintf("mx%d", i/2)); err != nil {
					errs <- err
				}
				return
			}
			code, body := act1(t, app, admin, "catalog.upsert_category", map[string]any{"category_id": fmt.Sprintf("CX%d", i), "name": fmt.Sprintf("Campur %d", i), "active": true, "version": 0})
			if code != 200 {
				errs <- fmt.Errorf("aksi staff %d: %d %s", i, code, body)
			}
		})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("deadlock: order dan aksi staff berbarengan tidak selesai dalam 10 detik")
	}
	close(errs)
	for e := range errs {
		t.Error(e)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("60 operasi campur: %v > 5s", elapsed)
	}

	// The feed must be gapless and carry both kinds of change.
	seen, last, cursor := map[string]int{}, int64(0), ""
	for {
		path := "/api/v1/sync/changes?limit=100"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		code, b := do(t, app, "GET", path, admin, "")
		if code != 200 {
			t.Fatalf("changes = %d %s", code, b)
		}
		page := dataOf(t, b)
		for _, c := range page["changes"].([]any) {
			m := c.(map[string]any)
			if pos := int64(m["position"].(float64)); pos != last+1 {
				t.Fatalf("celah feed: posisi %d setelah %d", pos, last)
			} else {
				last = pos
			}
			seen[fmt.Sprint(m["entity_type"])]++
		}
		if more, _ := page["has_more"].(bool); !more {
			break
		}
		cursor = page["next_cursor"].(string)
	}
	if seen["order"] < 30 || seen["catalog"] < 30 {
		t.Fatalf("feed kurang lengkap: %v", seen)
	}
	t.Logf("60 operasi campur selesai dalam %v, feed %v", time.Since(start), seen)
}

// lama: TestSoakOrderCycleKeepsInvariants
func TestSoakOrderCycleKeepsInvariants(t *testing.T) {
	raw := os.Getenv("SOAK_DURATION")
	if raw == "" {
		t.Skip("SOAK_DURATION not set")
	}
	duration, err := time.ParseDuration(raw)
	if err != nil {
		t.Fatal(err)
	}
	app, admin, _ := qaGate(t)
	const workers = 8
	for i := 0; i < workers; i++ {
		seedTable(t, fmt.Sprintf("SK%d", i))
	}
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	var done, failed atomic.Int64
	deadline := time.Now().Add(duration)
	gate(workers, func(w int) {
		for n := 0; time.Now().Before(deadline); n++ {
			id := fmt.Sprintf("sk-%d-%d", w, n)
			if webOrderClaim(t, app, fmt.Sprintf("SK%d", w), id) != nil {
				failed.Add(1)
				continue
			}
			code, _ := do(t, app, "POST", "/api/v1/staff/orders/"+id+"/verify-qris", admin,
				fmt.Sprintf(`{"provider_reference":"SOAK-%d-%d","receiving_account_key":"acct","amount_rp":22000}`, w, n))
			if code != 200 {
				failed.Add(1)
				continue
			}
			done.Add(1)
		}
	})
	t.Logf("soak %v: %d siklus, %d gagal", duration, done.Load(), failed.Load())
	if failed.Load() != 0 {
		t.Errorf("%d siklus gagal", failed.Load())
	}

	queued := int64(count(t, `select count(*) from orders where order_status='queued'`))
	verified := int64(count(t, `select count(*) from payments where status='verified'`))
	paid := count(t, `select coalesce(sum(paid_rp),0) from orders`)
	payments := count(t, `select coalesce(sum(amount_rp),0) from payments where status='verified'`)
	dupQueue := count(t, `select count(*) from (select queue_number from orders where queue_number is not null group by operational_session_id, queue_number having count(*)>1) d`)
	if queued != done.Load() || verified != done.Load() {
		t.Errorf("antrean %d, verifikasi %d, siklus selesai %d", queued, verified, done.Load())
	}
	if paid != payments {
		t.Errorf("orders.paid_rp %d != payments %d", paid, payments)
	}
	if dupQueue != 0 {
		t.Errorf("nomor antrean ganda: %d", dupQueue)
	}

	var after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&after)
	if after.HeapAlloc > 3*before.HeapAlloc+64<<20 {
		t.Errorf("heap tumbuh %d -> %d byte", before.HeapAlloc, after.HeapAlloc)
	}
	if sqlDB, err := db.DB(); err != nil {
		t.Fatal(err)
	} else if in := sqlDB.Stats().InUse; in != 0 {
		t.Errorf("koneksi bocor: %d", in)
	}
}

// lama: TestCustomerPaymentInstructionsFromConfig
func TestCustomerPaymentInstructionsFromEnvConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "qris.png")
	if err := os.WriteFile(file, pngHeader, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QRIS_MERCHANT_NAME", "The Kujie")
	t.Setenv("QRIS_IMAGE_FILE", file)
	app := orderApp(t)
	s := openT1(t, app)
	code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "pay-1", basket("pay-1", menuPrice, 1, ""))
	if code != 201 {
		t.Fatalf("create: %d %s", code, b)
	}
	d := dataOf(t, b)
	if m, u := instructionsOf(t, b); m != "The Kujie" || u != qrisImagePath || d["total_due_rp"] != float64(menuPrice) {
		t.Fatalf("payload: %s", b)
	}
	c, ct, img := guestGet(t, app, qrisImagePath)
	if c != 200 || ct != "image/png" || string(img) != string(pngHeader) {
		t.Fatalf("image: %d %q", c, ct)
	}
	// detail and submission lookup carry the same instructions
	for _, path := range []string{"/api/v1/customer/orders/pay-1", "/api/v1/customer/submissions/pay-1"} {
		if code, r := guest(t, app, s, "GET", path, "", ""); code != 200 || !strings.Contains(r, `"merchant_name":"The Kujie"`) {
			t.Fatalf("%s lacks instructions: %d %s", path, code, r)
		}
	}
}

// lama: TestCustomerPaymentWithoutQRISConfigIsExplicit
func TestCustomerPaymentWithoutQRISConfigIsExplicit(t *testing.T) {
	t.Setenv("QRIS_MERCHANT_NAME", "")
	t.Setenv("QRIS_IMAGE_FILE", "")
	app, _, _ := qaApp(t)
	if code, _, _ := guestGet(t, app, qrisImagePath); code != 404 {
		t.Fatalf("image without config: %d", code)
	}
	// ponytail: the old unit check loadQRIS(missing file) == nil is asserted through HTTP: a missing file disables QRIS.
	t.Setenv("QRIS_MERCHANT_NAME", "x")
	t.Setenv("QRIS_IMAGE_FILE", filepath.Join(t.TempDir(), "missing.png"))
	app, _, cashier := qaApp(t)
	if code, _, _ := guestGet(t, app, qrisImagePath); code != 404 {
		t.Fatalf("missing file must disable QRIS, not show a broken code: %d", code)
	}
	if code, b := do(t, app, "GET", "/api/v1/staff/settings/qris", cashier, ""); code != 200 || !strings.Contains(b, `"configured":false`) {
		t.Fatalf("settings = %d %s", code, b)
	}
}

// lama: TestCustomerOrderAndVerifyE2E (m1 25000 + option large 3000 = 28000)
func TestCustomerOrderOptionReplayVerifyAndVerifyByCode(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	s := openT1(t, app)
	const total = menuPrice + 3000
	ord := func(id string, total int64, extra string) string { return basket(id, total, 1, extra) }
	opt := `,"notes":"","option_ids":["large"]`
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "ord-1", ord("ord-1", total, opt)); code != 201 {
		t.Fatalf("create order: %d %s", code, b)
	}
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "ord-1", ord("ord-1", total, opt)); code != 200 { // a retry is not a second creation
		t.Fatalf("idempotent replay: %d %s", code, b)
	}
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "ord-2", ord("ord-2", menuPrice, "")); code != 409 {
		t.Fatalf("active unpaid: %d %s", code, b)
	}
	if code, b := claim(t, app, s, "ord-1"); code != 200 {
		t.Fatalf("claim: %d %s", code, b)
	}
	code, b := do(t, app, "POST", "/api/v1/staff/orders/ord-1/verify-qris", cashier, fmt.Sprintf(`{"provider_reference":"QRIS-001","amount_rp":%d}`, total))
	if code != 200 {
		t.Fatalf("verify: %d %s", code, b)
	}
	if o, _ := dataOf(t, b)["order"].(map[string]any); o["queue_number"] != float64(1) || o["order_status"] != "queued" {
		t.Fatalf("queue/status: %s", b)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/ord-1/verify-qris", cashier, fmt.Sprintf(`{"provider_reference":"QRIS-001","amount_rp":%d}`, total)); code != 409 {
		t.Fatalf("double verify: %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/staff/orders/ord-x/verify-qris", cashier, `{"provider_reference":"QRIS-002","amount_rp":1000}`); code != 404 {
		t.Fatalf("unknown order: %d", code)
	}
	// verification by order code (kasir types P-xxxx), not only id
	code, b = guest(t, app, s, "POST", "/api/v1/customer/orders", "ord-code", ord("ord-code", total, opt))
	if code != 201 {
		t.Fatalf("order2: %d %s", code, b)
	}
	if code, b := claim(t, app, s, "ord-code"); code != 200 {
		t.Fatalf("claim2: %d %s", code, b)
	}
	oc, _ := dataOf(t, b)["order_code"].(string)
	_ = oc
	if code, b := do(t, app, "POST", "/api/v1/staff/orders/"+orderCode(t, "ord-code")+"/verify-qris", cashier, fmt.Sprintf(`{"provider_reference":"QRIS-CODE","amount_rp":%d}`, total)); code != 200 {
		t.Fatalf("verify by code: %d %s", code, b)
	}
}

// lama: TestTakeawayFeeAndPartialThenFull (menu 20000 + fee 2000 = 22000)
func TestTakeawayFeePartialThenFullPayment(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	exec(t, `update menu_items set price_rp=20000 where id='m1'`)
	s := openT1(t, app)
	body := `{"order_id":"ord-t","service_type":"takeaway","accepted_total_rp":22000,"items":[{"item_id":"i1","menu_id":"m1","quantity":1}]}`
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "ord-t", body); code != 201 {
		t.Fatalf("takeaway order: %d %s", code, b)
	}
	if code, b := claim(t, app, s, "ord-t"); code != 200 {
		t.Fatalf("claim: %d %s", code, b)
	}
	verify := func(ref string, amount int) (int, map[string]any) {
		code, b := do(t, app, "POST", "/api/v1/staff/orders/ord-t/verify-qris", cashier, fmt.Sprintf(`{"provider_reference":%q,"amount_rp":%d}`, ref, amount))
		if code != 200 {
			t.Fatalf("verify %s: %d %s", ref, code, b)
		}
		o, _ := dataOf(t, b)["order"].(map[string]any)
		return code, o
	}
	_, o := verify("QRIS-A", 10000)
	if q, _ := o["queue_number"].(float64); o["payment_status"] != "partial" || o["remaining_due_rp"] != float64(12000) || q != 0 {
		t.Fatalf("partial: %v", o)
	}
	_, o = verify("QRIS-B", 12000)
	if o["payment_status"] != "verified" || o["queue_number"] != float64(1) {
		t.Fatalf("full: %v", o)
	}
}

// lama: TestServiceStatusWhenNoOpenSession
func TestServiceStatusReadableWhenNoOpenSession(t *testing.T) {
	app := newApp(t)
	if code, b := do(t, app, "GET", "/api/v1/customer/service-status", "", ""); code != 200 || !strings.Contains(b, `"ordering_open":false`) {
		t.Fatalf("status tutup tidak terbaca: %d %s", code, b)
	}
}

// lockedBuf is a log sink safe for background goroutines.
type lockedBuf struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type sinkHook struct{ buf *lockedBuf }

func (sinkHook) Levels() []logrus.Level { return logrus.AllLevels }

func (h sinkHook) Fire(e *logrus.Entry) error {
	s, err := e.String()
	_, _ = h.buf.Write([]byte(s))
	return err
}

// lama: TestLogsRedactCredentialsAndTokens (hook and output on the app logger, trace level: nothing may leak)
func TestLogsRedactCredentialsAndTokens(t *testing.T) {
	app := newApp(t)
	var buf lockedBuf
	oldHooks, oldOut, oldLevel := log.ReplaceHooks(make(logrus.LevelHooks)), log.Out, log.GetLevel()
	t.Cleanup(func() { log.ReplaceHooks(oldHooks); log.SetOutput(oldOut); log.SetLevel(oldLevel) })
	log.AddHook(sinkHook{&buf})
	log.SetOutput(&buf)
	log.SetLevel(logrus.TraceLevel)

	token := login(t, app, "cashier")
	do(t, app, "GET", "/api/v1/staff/me", token, "")
	do(t, app, "POST", "/api/v1/staff/auth/login", "", loginBody("cashier", "wrong-"+testPassword))
	logged := buf.String()
	for _, secret := range []string{testPassword, token} {
		if secret != "" && strings.Contains(logged, secret) {
			t.Fatalf("log must not contain the secret %q", secret)
		}
	}
}

// lama: TestWorkRules (conflict before queue, over-production, produce then deliver completes the order)
func TestWorkRulesThroughSyncPush(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	s := openT1(t, app)
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "w1", basket("w1", 2*menuPrice, 2, "")); code != 201 {
		t.Fatalf("order = %d %s", code, b)
	}
	prod := func(id string, delta, version int) string {
		return fmt.Sprintf(`{"order_id":"w1","group_id":"bar","quantity_delta":%d,"expected_version":%d}`, delta, version)
	}
	// not queued yet -> production conflict
	if out, _ := push(t, app, cashier, pushAction{ID: "p0", Type: "work.record_production", Payload: prod("p0", 1, 1)}); out["p0"] != "conflict" {
		t.Fatalf("production before queue = %s", out["p0"])
	}
	if code, b := claim(t, app, s, "w1"); code != 200 {
		t.Fatalf("claim = %d %s", code, b)
	}
	verifyQRIS(t, app, cashier, "w1", "ref-2", 0, 200)
	// over-produce rejected
	if out, codes := push(t, app, cashier, pushAction{ID: "p1", Type: "work.record_production", Payload: prod("p1", 5, 1)}); out["p1"] != "conflict" || codes["p1"] != "VERSION_CONFLICT" {
		t.Fatalf("overproduce = %s %s", out["p1"], codes["p1"])
	}
	// produce 2, deliver, order completes
	push(t, app, cashier, pushAction{ID: "p2", Type: "work.record_production", Payload: prod("p2", 2, 1)})
	if status, _, _ := orderRow(t, "w1"); status != "queued" {
		t.Fatalf("status after production = %s", status)
	}
	push(t, app, cashier, pushAction{ID: "d1", Type: "work.record_delivery", Payload: `{"order_id":"w1","group_id":"bar","expected_version":2}`})
	if status, _, _ := orderRow(t, "w1"); status != "completed" {
		t.Fatalf("status after delivery = %s", status)
	}
}

// lama: TestMenuRejectsInvalidCatalogConfiguration
func TestMenuRejectsInvalidCatalogConfiguration(t *testing.T) {
	app, admin, cashier := qaApp(t)
	base := func(mut func(map[string]any)) map[string]any {
		p := map[string]any{"menu_id": "MX", "category_id": "C1", "work_group_id": "WG1", "name": "X", "price_rp": 1000, "active": true, "version": 0}
		mut(p)
		return p
	}
	for name, p := range map[string]map[string]any{
		"unknown media":    base(func(p map[string]any) { p["media_id"] = strings.Repeat("a", 64) }),
		"malformed media":  base(func(p map[string]any) { p["media_id"] = "../../etc/passwd" }),
		"negative price":   base(func(p map[string]any) { p["price_rp"] = -1 }),
		"negative order":   base(func(p map[string]any) { p["display_order"] = -1 }),
		"missing category": base(func(p map[string]any) { p["category_id"] = "NOPE" }),
		"missing group":    base(func(p map[string]any) { p["work_group_id"] = "NOPE" }),
		"long description": base(func(p map[string]any) { p["description"] = strings.Repeat("a", 501) }),
		"unknown option":   base(func(p map[string]any) { p["option_group_ids"] = []string{"NOPE"} }),
	} {
		if code, body := act1(t, app, admin, "catalog.upsert_menu", p); code != 400 {
			t.Errorf("%s = %d %s", name, code, body)
		}
	}
	if code, _ := act1(t, app, cashier, "catalog.upsert_menu", base(func(map[string]any) {})); code != 403 {
		t.Errorf("cashier edit = %d", code)
	}
	if code, _ := act1(t, app, admin, "catalog.upsert_option_group", map[string]any{"group_id": "G", "name": "", "min": 0, "max": 1, "version": 0}); code != 400 {
		t.Errorf("nameless option group = %d", code)
	}
	if code, _ := act1(t, app, admin, "catalog.upsert_category", map[string]any{"category_id": "CZ", "name": "Z", "display_order": -2, "active": true}); code != 400 {
		t.Errorf("negative category order = %d", code)
	}
}

// lama: TestStaleMenuEditIsAConflictAndKeepsNewerPrice
func TestStaleMenuEditIsAConflictAndKeepsNewerPrice(t *testing.T) {
	app, admin, _ := qaApp(t)
	edit := func(price, version int) int {
		code, _ := act1(t, app, admin, "catalog.upsert_menu", map[string]any{"menu_id": "M1", "category_id": "C1", "work_group_id": "WG1", "name": "Es Kopi Susu", "price_rp": price, "active": true, "version": version})
		return code
	}
	if edit(23000, 1) != 200 {
		t.Fatal("first edit")
	}
	if edit(99999, 1) != 409 {
		t.Fatal("a tablet holding the old version must lose")
	}
	if got := catalogItems(t, app)[0]["price_rp"].(float64); got != 23000 {
		t.Fatalf("price = %v", got)
	}
}

// lama: TestCashSaleShortTenderRejected (outcome "rejected" through sync push)
func TestCashSaleShortTenderIsRejectedOutcome(t *testing.T) {
	app := orderApp(t)
	cashier := login(t, app, "cashier")
	out, codes := push(t, app, cashier, pushAction{ID: "cs2", Type: "order.record_cash_sale",
		Payload: `{"order_id":"cash-o2","service_type":"dine_in","items":[{"item_id":"i1","menu_id":"m1","quantity":1}],"accepted_total_rp":25000,"cash_tendered_rp":10000}`})
	if out["cs2"] != "rejected" {
		t.Fatalf("outcome = %s %s", out["cs2"], codes["cs2"])
	}
	if n := count(t, `select count(*) from orders where id='cash-o2'`); n != 0 {
		t.Fatalf("short tender left %d orders", n)
	}
}

// lama: TestDataset10000OrdersReadsAndClosingWithinBudget (same 200 ms p95 / 5 s budgets, seed through SQL like the old test)
func TestDataset10000OrdersReadsAndClosingWithinBudget(t *testing.T) {
	const (
		datasetOrders   = 10000
		readBudgetP95   = 200 * time.Millisecond
		closingBudget   = 5 * time.Second
		datasetSession  = "qa-gate"
		datasetCustomer = "ds-customer"
	)
	app, admin, cashier := qaGate(t)
	for _, q := range []string{
		`insert into customer_sessions(id,table_id,token_hash,expires_at) values('` + datasetCustomer + `','T1','\x00d5',now()+interval '1 day')`,
		// 9.700 finished, 200 queued, 100 waiting for verification; one queue number per queued order.
		`insert into orders(id,code,operational_session_id,customer_session_id,table_id,service_type,order_status,payment_status,queue_number,
			subtotal_rp,total_rp,paid_rp,remaining_due_rp,source,created_at,received_at,version)
		 select 'ds-'||g,'DS'||lpad(g::text,6,'0'),'` + datasetSession + `',case when g%10=0 then '` + datasetCustomer + `' end,'T1','dine_in',
			case when g<=9700 then 'completed' when g<=9900 then 'queued' else 'awaiting_verification' end,
			case when g<=9900 then 'paid' else 'claimed' end,
			case when g>9700 and g<=9900 then g-9700 end,
			22000,22000,case when g<=9900 then 22000 else 0 end,case when g<=9900 then 0 else 22000 end,'table',
			now()-make_interval(secs=>(10000-g)),now()-make_interval(secs=>(10000-g)),1
		 from generate_series(1,10000) g`,
		`insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,verified_at,created_at,version)
		 select 'dp-'||g,'ds-'||g,case when g%2=0 then 'cash' else 'qris' end,'verified',22000,'',case when g%2=1 then 'REF'||g end,now(),now(),1
		 from generate_series(1,9900) g`,
		`insert into cash_ledger_entries(id,cash_account_id,operational_session_id,payment_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at)
		 select 'dl-'||g,'drawer','` + datasetSession + `','dp-'||g,'in',22000,'sale','x',(select id from staff_users limit 1),'cashier',now()-make_interval(secs=>(10000-g))
		 from generate_series(2,9900,2) g`,
		`analyze orders, payments, cash_ledger_entries`,
	} {
		exec(t, q)
	}

	p95 := func(name string, n int, path, token string) time.Duration {
		t.Helper()
		d := make([]time.Duration, n)
		for i := range d {
			start := time.Now()
			if code, b := do(t, app, "GET", path, token, ""); code != 200 {
				t.Fatalf("%s: status %d %s", name, code, b)
			}
			d[i] = time.Since(start)
		}
		sort.Slice(d, func(a, b int) bool { return d[a] < d[b] })
		got := d[n*95/100]
		t.Logf("%-28s p95 %v (max %v)", name, got, d[n-1])
		return got
	}
	for name, c := range map[string]struct{ path, token string }{
		"antrean queued":         {"/api/v1/staff/orders?status=queued", cashier},
		"antrean verifikasi":     {"/api/v1/staff/orders?status=awaiting_verification", cashier},
		"pesanan per kode":       {"/api/v1/staff/orders/DS005000", cashier},
		"riwayat kas halaman":    {"/api/v1/staff/cash-movements?limit=50", cashier},
		"closing-check":          {"/api/v1/staff/operational-sessions/" + datasetSession + "/closing-check", cashier},
		"riwayat sesi":           {"/api/v1/staff/operational-sessions", admin},
		"laporan sesi (history)": {"/api/v1/staff/history?session_id=" + datasetSession, admin},
	} {
		if got := p95(name, 40, c.path, c.token); got > readBudgetP95 && !strings.HasPrefix(name, "laporan") && name != "closing-check" {
			t.Errorf("%s p95 %v > %v", name, got, readBudgetP95)
		} else if got > closingBudget {
			t.Errorf("%s p95 %v > %v", name, got, closingBudget)
		}
	}

	start := time.Now()
	before, err := backup.TakeSnapshotDB(context.Background(), db)
	if err != nil || before.Counts["orders"] < datasetOrders {
		t.Fatalf("snapshot: %v %+v", err, before.Counts)
	}
	if took := time.Since(start); took > closingBudget {
		t.Errorf("rekonsiliasi snapshot %v > %v", took, closingBudget)
	}
	t.Logf("rekonsiliasi snapshot %v", time.Since(start))

	// Hot queries must not scan the whole table.
	for name, q := range map[string]string{
		"antrean":           `select * from orders where order_status='queued' order by queue_number nulls last, code`,
		"pesanan per kode":  `select * from orders where code='DS005000'`,
		"riwayat pelanggan": `select * from orders where customer_session_id='` + datasetCustomer + `' order by created_at desc, id limit 50`,
		"riwayat transaksi": `select * from orders where paid_rp>0 order by created_at desc, id limit 51`,
		"kas semua akun":    `select * from cash_ledger_entries order by occurred_at desc, id desc limit 51`,
		"kas per sesi":      `select * from cash_ledger_entries where operational_session_id='` + datasetSession + `' order by occurred_at, id`,
		"kas halaman":       `select * from cash_ledger_entries where cash_account_id='drawer' order by occurred_at, id limit 50`,
	} {
		var plan []string
		if err := db.Raw("explain " + q).Scan(&plan).Error; err != nil {
			t.Fatal(err)
		}
		if text := strings.Join(plan, "\n"); strings.Contains(text, "Seq Scan on orders") || strings.Contains(text, "Seq Scan on cash_ledger") {
			t.Errorf("%s memindai seluruh tabel:\n%s", name, text)
		}
	}
}

// lama: TestMenuEditorActiveCopyAndAdminReads
func TestMenuEditorActiveCopyAndAdminReads(t *testing.T) {
	app, admin, cashier := qaGate(t)
	act1(t, app, admin, "catalog.upsert_option_group", map[string]any{"group_id": "G1", "name": "Ukuran", "min": 0, "max": 1, "active": true, "version": 0,
		"options": []map[string]any{{"option_id": "O1", "name": "Large", "price_rp": 5000}}})
	// duplicate option ids rejected
	if code, _ := act1(t, app, admin, "catalog.upsert_option_group", map[string]any{"group_id": "G9", "name": "x", "min": 0, "max": 1, "version": 0,
		"options": []map[string]any{{"option_id": "D", "name": "a"}, {"option_id": "D", "name": "b"}}}); code != 400 {
		t.Fatalf("duplicate options = %d", code)
	}
	if code, body := act1(t, app, admin, "catalog.copy_option_group", map[string]any{"source_group_id": "G1", "group_id": "G1b", "name": "Ukuran XL"}); code != 200 {
		t.Fatalf("copy %d %s", code, body)
	}
	act1(t, app, admin, "catalog.upsert_menu", map[string]any{"menu_id": "ME1", "category_id": "C1", "work_group_id": "WG1", "name": "Mocha", "price_rp": 1000, "active": true, "available": true, "version": 0})
	active := func(tok string, v int) int {
		code, _ := act1(t, app, tok, "catalog.set_menu_active", map[string]any{"menu_id": "ME1", "active": false, "expected_version": v})
		return code
	}
	if code := active(cashier, 1); code != 403 {
		t.Fatalf("cashier = %d", code)
	}
	if code := active(admin, 99); code != 409 {
		t.Fatalf("stale = %d", code)
	}
	if code := active(admin, 1); code != 200 {
		t.Fatalf("deactivate = %d", code)
	}
	for path, key := range map[string]string{"/api/v1/admin/catalog/menu-items": "menu_items", "/api/v1/admin/catalog/option-groups": "option_groups"} {
		if code, _ := do(t, app, "GET", path, cashier, ""); code != 403 {
			t.Fatalf("cashier %s = %d", path, code)
		}
		code, b := do(t, app, "GET", path, admin, "")
		if code != 200 || !strings.Contains(b, key) {
			t.Fatalf("%s = %d %s", path, code, b)
		}
		if key == "menu_items" && !strings.Contains(b, `"ME1"`) {
			t.Fatalf("inactive menu missing: %s", b)
		}
		if key == "option_groups" && !strings.Contains(b, "G1b") {
			t.Fatalf("copied group missing: %s", b)
		}
	}
	// guest catalog hides the inactive menu
	if _, b := do(t, app, "GET", "/api/v1/customer/catalog", "", ""); strings.Contains(b, `"ME1"`) {
		t.Fatal("inactive menu leaked to guests")
	}
}

// lama: TestP7StateSurvivesRestart (a second app over the same database)
func TestStateSurvivesRestart(t *testing.T) {
	app, admin, _ := qaGate(t)
	code, b := do(t, app, "GET", "/api/v1/staff/operational-sessions/current", admin, "")
	id, _ := dataOf(t, b)["session_id"].(string)
	if code != 200 || id == "" {
		t.Fatalf("current = %d %s", code, b)
	}
	app2 := buildApp()
	code, b = do(t, app2, "GET", "/api/v1/staff/operational-sessions/current", login(t, app2, "admin"), "")
	if code != 200 || !strings.Contains(b, id) {
		t.Fatalf("session lost after restart: %d %s", code, b)
	}
}

// lama: TestOrderTotalsParityCustomerStaffSync
func TestOrderTotalsParityCustomerStaffSync(t *testing.T) {
	app, admin, _ := qaGate(t)
	const fee = 2000
	s := openT1(t, app)
	body := fmt.Sprintf(`{"order_id":"par1","service_type":"takeaway","accepted_total_rp":%d,"items":[{"item_id":"x-par1","menu_id":"M1","quantity":1}]}`, 22000+fee)
	if code, b := guest(t, app, s, "POST", "/api/v1/customer/orders", "par1", body); code != 201 {
		t.Fatalf("create: %d %s", code, b)
	}
	_, cb := guest(t, app, s, "GET", "/api/v1/customer/orders/par1", "", "")
	cust := dataOf(t, cb)
	code, _ := cust["order_code"].(string)
	dcode, db1 := do(t, app, "GET", "/api/v1/staff/orders/"+code, admin, "")
	if dcode != 200 {
		t.Fatalf("detail: %d %s", dcode, db1)
	}
	sd := dataOf(t, db1)
	if arr, ok := sd["removed_items"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("staff removed_items must be []: %v", sd["removed_items"])
	}
	status, _ := cust["order_status"].(string)
	_, lb := do(t, app, "GET", "/api/v1/staff/orders?status="+status, admin, "")
	var ld map[string]any
	for _, o := range dataOf(t, lb)["items"].([]any) {
		if m := o.(map[string]any); m["order_id"] == "par1" {
			ld = m
		}
	}
	if ld == nil {
		t.Fatalf("order not in staff list (status %s)", status)
	}
	_, sb := do(t, app, "GET", "/api/v1/sync/changes?limit=200", admin, "")
	var sy map[string]any
	for _, c := range dataOf(t, sb)["changes"].([]any) {
		m := c.(map[string]any)
		if d, _ := m["data"].(map[string]any); m["type"] == "order.upsert" && d["order_id"] == "par1" {
			sy = d
		}
	}
	if sy == nil {
		t.Fatal("no order.upsert for par1")
	}
	if arr, ok := sy["removed_items"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("sync removed_items must be []: %v", sy["removed_items"])
	}
	for name, m := range map[string]map[string]any{"staff detail": sd, "sync": sy} {
		its, _ := m["items"].([]any)
		if len(its) == 0 {
			t.Fatalf("%s items empty", name)
		}
		if id, ok := its[0].(map[string]any)["menu_id"].(string); !ok || id != "M1" {
			t.Errorf("%s items[0].menu_id = %v, want M1", name, its[0].(map[string]any)["menu_id"])
		}
	}
	if fmt.Sprint(cust["total_due_rp"]) != fmt.Sprint(22000+fee) {
		t.Fatalf("customer total %v want %d (fee %d)", cust["total_due_rp"], 22000+fee, fee)
	}
	for name, m := range map[string]map[string]any{"staff detail": sd, "staff list": ld, "sync": sy} {
		for _, k := range []string{"total_due_rp", "takeaway_fee_rp"} {
			if fmt.Sprint(m[k]) != fmt.Sprint(cust[k]) {
				t.Errorf("%s %s = %v, customer = %v", name, k, m[k], cust[k])
			}
		}
	}
}
