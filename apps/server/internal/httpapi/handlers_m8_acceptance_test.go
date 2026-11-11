package httpapi

import (
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// T095: acceptance FR120-FR124, admin vs kasir, lewat router nyata + PostgreSQL.
// Satu test per alur; tiap test memakai fixture bersih.

func m8Mutations403(t *testing.T, h http.Handler, cashier string, acts map[string]any) {
	t.Helper()
	for typ, payload := range acts {
		if code, body := qaAction(t, h, cashier, typ, payload); code != 403 {
			t.Fatalf("kasir %s = %d %s, want 403", typ, code, body)
		}
	}
}

func m8Guest(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	if rec.Code != 200 && rec.Code != 201 {
		t.Fatalf("session = %d %s", rec.Code, rec.Body.String())
	}
	return cookiesOf(rec)
}

func m8WebOrder(t *testing.T, h http.Handler, id string) (cookie string, body string) {
	t.Helper()
	cookie = m8Guest(t, h)
	w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, id, guestBasket(id, qaPrice(t, h), qaMenuItem(t, h), 1))
	if w.Code != 201 {
		t.Fatalf("web order %s = %d %s", id, w.Code, w.Body.String())
	}
	return cookie, w.Body.String()
}

// Alur 1 (FR120): daftar QR meja, nonaktif/aktif, regenerasi, kasir 403.
func TestM8AcceptanceTableQR(t *testing.T) {
	h, pool, admin, cashier := brandFixture(t)
	list := tablesOf(t, h, admin)
	if len(list) != 1 || list[0]["id"] != "T1" || tokenOf(t, list[0]["qr_url"]) != "TOKEN1" {
		t.Fatalf("list = %v", list)
	}
	if code, b := qaAction(t, h, admin, "table.set_active", map[string]any{"table_id": "T1", "active": false, "expected_version": 1}); code != 200 {
		t.Fatalf("deactivate = %d %s", code, b)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	if tableCtx(t, h, "TOKEN1") != 404 || rec.Code != 404 {
		t.Fatalf("inactive: ctx/session must be 404, session=%d", rec.Code)
	}
	if code, b := qaAction(t, h, admin, "table.set_active", map[string]any{"table_id": "T1", "active": true, "expected_version": 2}); code != 200 || tableCtx(t, h, "TOKEN1") != 200 {
		t.Fatalf("reactivate = %d %s", code, b)
	}
	code, body := qaAction(t, h, admin, "table.regenerate_qr", map[string]any{"table_id": "T1", "expected_version": 3})
	if code != 200 {
		t.Fatalf("regenerate = %d %s", code, body)
	}
	var out struct {
		Data struct {
			QRURL string `json:"qr_url"`
		} `json:"data"`
	}
	_ = json.Unmarshal([]byte(body), &out)
	fresh := tokenOf(t, out.Data.QRURL)
	if fresh == "TOKEN1" || tableCtx(t, h, "TOKEN1") != 404 || tableCtx(t, h, fresh) != 200 {
		t.Fatal("old QR must be 404, new 200")
	}
	v := tablesOf(t, h, cashier)[0]["version"]
	m8Mutations403(t, h, cashier, map[string]any{
		"table.set_active":    map[string]any{"table_id": "T1", "active": false, "expected_version": 4},
		"table.regenerate_qr": map[string]any{"table_id": "T1", "expected_version": 4},
		"table.upsert":        map[string]any{"table_id": "T9", "name": "X", "code": "X9", "active": true},
	})
	if tablesOf(t, h, admin)[0]["version"] != v || tableCtx(t, h, fresh) != 200 {
		t.Fatal("kasir attempt changed the table")
	}
	if n := count(t, pool, `select count(*) from audit_log where action in ('table.set_active','table.regenerate_qr') and actor_role='admin'`); n != 3 {
		t.Fatalf("audit = %d, want 3", n)
	}
}

// Alur 2 (FR122): label kasir wajib dan tampil di antrean, riwayat, order/receipt.
func TestM8AcceptanceCustomerLabel(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	// QRIS: tanpa label ditolak, dengan label diterima.
	noLabel := qrisSale("m8-noq", qrisSaleTotal)
	delete(noLabel, "customer_label")
	if code, b := qaAction(t, h, cashier, "order.create_qris_sale", noLabel); code != 400 || !strings.Contains(b, "INVALID_CUSTOMER_LABEL") {
		t.Fatalf("qris no label = %d %s", code, b)
	}
	if code, b := qaAction(t, h, cashier, "order.create_qris_sale", qrisSale("m8-q", qrisSaleTotal)); code != 200 {
		t.Fatalf("qris label = %d %s", code, b)
	}
	if rec := qrisVerify(t, h, cashier, "m8-q", "M8-REF-1", qrisSaleTotal); rec.Code != 200 {
		t.Fatalf("verify = %d %s", rec.Code, rec.Body.String())
	}
	// Tunai (sync push): label berlaku; blank/61 karakter ditolak.
	push := func(id, field string) string {
		res := p6Push(t, h, cashier, fmt.Sprintf(`{"actions":[{"action_id":"a-%s","type":"order.record_cash_sale","device_sequence":1,"occurred_at":"2026-11-05T02:05:00Z","payload":{%s"order_id":"%s","service_type":"takeaway","items":[{"item_id":"i1","menu_id":"M1","quantity":1}],"accepted_total_rp":24000,"cash_tendered_rp":50000}}]}`, id, field, id))
		return fmt.Sprint(res[0]["outcome"])
	}
	if o := push("m8-blank", `"customer_label":"   ",`); o != "rejected" {
		t.Fatalf("cash blank = %s", o)
	}
	if o := push("m8-long", fmt.Sprintf(`"customer_label":%q,`, strings.Repeat("x", 61))); o != "rejected" {
		t.Fatalf("cash 61 = %s", o)
	}
	if o := push("m8-c", `"customer_label":"Sari",`); o != "accepted" {
		t.Fatalf("cash label = %s", o)
	}
	// Antrean (cash lunas -> queued), riwayat search, detail order.
	_, q := p6Get(t, h, cashier, "/api/v1/staff/orders?status=queued")
	var found bool
	for _, it := range q["data"].(map[string]any)["items"].([]any) {
		if m := it.(map[string]any); m["order_id"] == "m8-c" && m["customer_label"] == "Sari" {
			found = true
		}
	}
	if !found {
		t.Fatalf("queue lacks label: %v", q)
	}
	for term, id := range map[string]string{"budi": "m8-q", "sari": "m8-c"} {
		_, out := p6Get(t, h, cashier, "/api/v1/staff/transactions?q="+term)
		items := out["data"].(map[string]any)["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["order_id"] != id {
			t.Fatalf("search %q = %v", term, items)
		}
	}
	for id, want := range map[string]string{"m8-q": "Budi", "m8-c": "Sari"} {
		var code string
		if err := pool.QueryRow(t.Context(), `select code from orders where id=$1`, id).Scan(&code); err != nil {
			t.Fatal(err)
		}
		c, out := p6Get(t, h, cashier, "/api/v1/staff/orders/"+code)
		if c != 200 || out["data"].(map[string]any)["customer_label"] != want {
			t.Fatalf("receipt order %s = %d %v", id, c, out)
		}
	}
}

func m8Instructions(t *testing.T, body string) (merchant, url string) {
	t.Helper()
	var out struct {
		Data struct {
			Pay struct {
				Merchant string `json:"merchant_name"`
				URL      string `json:"qr_url"`
			} `json:"payment_instructions"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.Pay.Merchant, out.Data.Pay.URL
}

// Alur 3 (FR123): admin unggah QRIS, order baru memakai gambar aktif, kasir 403.
func TestM8AcceptanceQRISImage(t *testing.T) {
	t.Setenv("QRIS_MERCHANT_NAME", "")
	t.Setenv("QRIS_IMAGE_FILE", "")
	h, pool, admin, cashier := brandFixture(t)
	red, blue := photo(t, 300, 300, color.RGBA{200, 0, 0, 255}), photo(t, 320, 320, color.RGBA{0, 0, 200, 255})
	if rec := qrisUpload(h, cashier, "Kafe", red); rec.Code != 403 {
		t.Fatalf("kasir upload = %d", rec.Code)
	}
	if n := count(t, pool, `select count(*) from qris_settings`); n != 0 {
		t.Fatal("kasir upload created a setting")
	}
	if rec := qrisUpload(h, admin, "Kafe Satu", red); rec.Code != 200 {
		t.Fatalf("upload 1 = %d %s", rec.Code, rec.Body.String())
	}
	cookie1, b1 := m8WebOrder(t, h, "m8-w1")
	if m, u := m8Instructions(t, b1); m != "Kafe Satu" || u != qrisImagePath {
		t.Fatalf("order1 instructions = %s", b1)
	}
	img1 := guestCall(h, "GET", qrisImagePath, cookie1, "", "")
	if img1.Code != 200 || img1.Body.Len() == 0 {
		t.Fatalf("image1 = %d", img1.Code)
	}
	var before string
	if err := pool.QueryRow(t.Context(), `select row(o.*)::text from orders o where id='m8-w1'`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if rec := qrisUpload(h, admin, "Kafe Dua", blue); rec.Code != 200 {
		t.Fatalf("upload 2 = %d %s", rec.Code, rec.Body.String())
	}
	cookie2, b2 := m8WebOrder(t, h, "m8-w2")
	if m, _ := m8Instructions(t, b2); m != "Kafe Dua" {
		t.Fatalf("order2 instructions = %s", b2)
	}
	img2 := guestCall(h, "GET", qrisImagePath, cookie2, "", "")
	if img2.Code != 200 || img2.Body.String() == img1.Body.String() {
		t.Fatal("new order must be served the newest image")
	}
	var after string
	if err := pool.QueryRow(t.Context(), `select row(o.*)::text from orders o where id='m8-w1'`).Scan(&after); err != nil || after != before {
		t.Fatalf("old order row changed:\n%s\n%s", before, after)
	}
	if n := count(t, pool, `select count(*) from audit_log where action='settings.set_qris' and actor_id='admin'`); n != 2 {
		t.Fatalf("audit = %d", n)
	}
}

// Alur 4 (FR124): template struk admin, GET mengikuti, 409 revisi lama, kasir 403.
func TestM8AcceptanceReceiptTemplate(t *testing.T) {
	h, pool, admin, cashier := brandFixture(t)
	if rec := putTemplate(t, h, cashier, nil); rec.Code != 403 {
		t.Fatalf("kasir put = %d", rec.Code)
	}
	if rec := putTemplate(t, h, admin, map[string]any{"cafe_name": "Kujie Satu", "paper_mm": 80}); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revision":1`) {
		t.Fatalf("put 1 = %d %s", rec.Code, rec.Body.String())
	}
	for _, tok := range []string{admin, cashier} {
		got := doRequest(t, h, "GET", "/api/v1/staff/settings/receipt-template", tok, "")
		if !strings.Contains(got.Body.String(), `"cafe_name":"Kujie Satu"`) || !strings.Contains(got.Body.String(), `"paper_mm":80`) {
			t.Fatalf("get = %s", got.Body.String())
		}
	}
	if rec := putTemplate(t, h, admin, map[string]any{"expected_revision": 0}); rec.Code != 409 || !strings.Contains(rec.Body.String(), "REVISION_CONFLICT") {
		t.Fatalf("stale = %d %s", rec.Code, rec.Body.String())
	}
	if rec := putTemplate(t, h, admin, map[string]any{"expected_revision": 1, "cafe_name": "Kujie Dua", "paper_mm": 58}); rec.Code != 200 {
		t.Fatalf("put 2 = %d %s", rec.Code, rec.Body.String())
	}
	got := doRequest(t, h, "GET", "/api/v1/staff/settings/receipt-template", cashier, "")
	if !strings.Contains(got.Body.String(), `"cafe_name":"Kujie Dua"`) || !strings.Contains(got.Body.String(), `"paper_mm":58`) {
		t.Fatalf("get after = %s", got.Body.String())
	}
	if n := count(t, pool, `select count(*) from audit_log where action='settings.update_receipt_template' and actor_id='admin'`); n != 2 {
		t.Fatalf("audit = %d", n)
	}
}

// Alur 5 (FR121): order meja web menghasilkan order.upsert dengan field untuk notifikasi Android.
func TestM8AcceptanceTableOrderChangeFeed(t *testing.T) {
	h, pool, _, cashier := brandFixture(t)
	cookie, _ := m8WebOrder(t, h, "m8-n1")
	pull := func() map[string]any {
		rec := m8Changes(t, h, cashier)
		var last map[string]any
		for _, c := range rec {
			if c.Type == "order.upsert" && c.EntityID == "m8-n1" {
				last = c.Data
			}
		}
		if last == nil {
			t.Fatalf("no order.upsert for m8-n1: %v", rec)
		}
		return last
	}
	last := pull()
	tbl, _ := last["table"].(map[string]any)
	if last["source"] != "table" || tbl["name"] != "Meja 1" || last["order_id"] != "m8-n1" || last["order_code"] == "" ||
		last["service_type"] != "dine_in" || last["payment_status"] != "unpaid" || last["order_status"] != "awaiting_payment" {
		t.Fatalf("payload = %v", last)
	}
	if v, ok := last["queue_number"]; !ok || v != nil {
		t.Fatalf("unpaid order: queue_number key must exist and be null: %v", last)
	}
	// Klaim bayar + verifikasi kasir: upsert berikutnya membawa nomor antrean.
	if code := qaClaim(t, h, cookie, "m8-n1"); code != 200 {
		t.Fatalf("claim = %d", code)
	}
	if code, b := qaVerify(t, h, cashier, "m8-n1", "M8-REF-N1", qaMenuPrice); code != 200 {
		t.Fatalf("verify = %d %s", code, b)
	}
	last = pull()
	if last["source"] != "table" || last["queue_number"] == nil || last["payment_status"] != "verified" {
		t.Fatalf("after verify payload = %v", last)
	}
	if n := count(t, pool, `select count(*) from change_log where operation='order.upsert' and entity_id='m8-n1' and payload->>'source'='table'`); n < 2 {
		t.Fatalf("change_log source=table rows = %d", n)
	}
}

type m8Change struct {
	Type     string         `json:"type"`
	EntityID string         `json:"entity_id"`
	Data     map[string]any `json:"data"`
}

func m8Changes(t *testing.T, h http.Handler, token string) []m8Change {
	t.Helper()
	rec := doRequest(t, h, "GET", "/api/v1/sync/changes", token, "")
	if rec.Code != 200 {
		t.Fatalf("changes = %d %s", rec.Code, rec.Body.String())
	}
	var feed struct {
		Data struct {
			Changes []m8Change `json:"changes"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &feed); err != nil {
		t.Fatal(err)
	}
	return feed.Data.Changes
}
