package httpapi

import (
	"image/color"

	"bytes"
	"context"
	"github.com/thekujie/server/internal/domain"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every action type in applyStaffAction must be listed in the role map, and the matrix holds for
// admin, cashier and anonymous callers. Unknown types are admin-only (403 for cashier).
func TestStaffActionRoleMatrix(t *testing.T) {
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, m := range regexp.MustCompile(`(?m)^\tcase "([a-z_]+\.[a-z_]+)":`).FindAllStringSubmatch(string(src), -1) {
		types = append(types, m[1])
	}
	if len(types) < 15 {
		t.Fatalf("dispatch scan found %d types", len(types))
	}
	h, admin, cashier := newTestAPILoggedIn(t)
	for _, typ := range types {
		allowed, listed := staffActionCashier[typ]
		if !listed {
			t.Errorf("%s missing from staffActionCashier", typ)
		}
		if code, _ := qaAction(t, h, "", typ, map[string]any{}); code != 401 {
			t.Errorf("%s anon = %d", typ, code)
		}
		code, body := qaAction(t, h, cashier, typ, map[string]any{})
		if allowed && code == 403 || !allowed && code != 403 {
			t.Errorf("%s cashier = %d (allowed=%v) %s", typ, code, allowed, body)
		}
		if code, body := qaAction(t, h, admin, typ, map[string]any{}); code == 403 || code == 401 {
			t.Errorf("%s admin = %d %s", typ, code, body)
		}
	}
	if code, _ := qaAction(t, h, cashier, "made.up_type", map[string]any{}); code != 403 {
		t.Errorf("unknown type for cashier = %d", code)
	}
}

func TestCashierCannotUpdateRounding(t *testing.T) {
	h, admin, cashier := newTestAPILoggedIn(t)
	p := map[string]any{"cash_rounding_mode": "none", "rounding_multiple_rp": 0, "takeaway_fee_rp": 9999, "expected_revision": 1}
	if code, body := qaAction(t, h, cashier, "settings.update_rounding", p); code != 403 {
		t.Fatalf("cashier = %d %s", code, body)
	}
	if code, body := qaAction(t, h, admin, "settings.update_rounding", p); code == 403 {
		t.Fatalf("admin = %d %s", code, body)
	}
}

// The printed token must reach the admin once, never change_log, processed_actions or audit_log.
func TestTableTokenNeverPersistedAndReplayWorks(t *testing.T) {
	h, pool, admin, _ := brandFixture(t)
	list := tablesOf(t, h, admin)
	if len(list) != 1 {
		t.Fatal(list)
	}
	body := `{"action_id":"regen-1","type":"table.regenerate_qr","payload":{"table_id":"T1","expected_version":1},"occurred_at":"2026-01-01T00:00:00Z"}`
	rec := doRequest(t, h, "POST", "/api/v1/staff/actions", admin, body)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "qr_url") {
		t.Fatalf("regen = %d %s", rec.Code, rec.Body.String())
	}
	token := tokenOf(t, tablesOf(t, h, admin)[0]["qr_url"])
	if len(token) < 20 {
		t.Fatal(token)
	}
	dup := doRequest(t, h, "POST", "/api/v1/staff/actions", admin, body)
	if dup.Code != 200 || strings.Contains(dup.Body.String(), token) || !strings.Contains(dup.Body.String(), `"version":2`) {
		t.Fatalf("replay = %d %s", dup.Code, dup.Body.String())
	}
	// table.upsert carries the raw code in its request and reply too.
	if code, b := qaAction(t, h, admin, "table.set_active", map[string]any{"table_id": "T1", "active": true, "expected_version": 2}); code != 200 || !strings.Contains(b, token) {
		t.Fatalf("set_active = %d %s", code, b)
	}
	for _, q := range []string{
		`select coalesce(string_agg(payload::text,' '),'') from change_log`,
		`select coalesce(string_agg(response::text,' '),'') from processed_actions`,
		`select coalesce(string_agg(metadata::text,' '),'') from audit_log`,
	} {
		var all string
		if err := pool.QueryRow(context.Background(), q).Scan(&all); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(all, token) || strings.Contains(all, "TOKEN1") || strings.Contains(all, "qr_url") {
			t.Fatalf("secret leaked by %s: %.300s", q, all)
		}
	}
}

func TestPublicBaseIgnoresForwardedHeadersAndHost(t *testing.T) {
	a := &API{}
	r := httptest.NewRequest("GET", "http://kafe.test/", nil)
	r.Header.Set("X-Forwarded-Proto", "https")
	if got := a.baseFor(r); got != "http://kafe.test" {
		t.Fatalf("dev base = %q", got)
	}
	r.Host = "evil.com/x?y"
	if got := a.baseFor(r); got != "" {
		t.Fatalf("bad host = %q", got)
	}
	if got := (&API{prodEnv: true}).baseFor(httptest.NewRequest("GET", "http://kafe.test/", nil)); got != "" {
		t.Fatalf("prod without base = %q", got)
	}
	if got := (&API{prodEnv: true, publicBaseURL: "https://kafe.example.com"}).baseFor(r); got != "https://kafe.example.com" {
		t.Fatalf("configured = %q", got)
	}
	if v := newTableView("", domainTable("abc")); v.QRURL != nil {
		t.Fatal("empty base must give null qr_url")
	}
}

func TestReceiptRejectsInvisibleFormatAndHonours58mm(t *testing.T) {
	h, _, admin, _ := brandFixture(t)
	for i, patch := range []map[string]any{
		{"cafe_name": "Ka\u200bfe"}, {"cafe_name": "Kafe\u202e"}, {"address": "Jl\u2066 1"}, {"footer": "x\ufeffy"},
		{"paper_mm": 58, "cafe_name": strings.Repeat("a", 33)}, {"paper_mm": 58, "address": "ok\n" + strings.Repeat("a", 33)},
	} {
		if rec := putTemplate(t, h, admin, patch); rec.Code != 400 {
			t.Fatalf("bad[%d] %v = %d %s", i, patch, rec.Code, rec.Body.String())
		}
	}
	if rec := putTemplate(t, h, admin, map[string]any{"paper_mm": 58, "cafe_name": strings.Repeat("a", 32), "address": strings.Repeat("b", 32), "footer": strings.Repeat("c", 200)}); rec.Code != 200 {
		t.Fatalf("58mm at limit = %d %s", rec.Code, rec.Body.String())
	}
	if rec := putTemplate(t, h, admin, map[string]any{"expected_revision": 1, "paper_mm": 80, "cafe_name": strings.Repeat("a", 40), "address": strings.Repeat("b", 40)}); rec.Code != 200 {
		t.Fatalf("80mm at limit = %d %s", rec.Code, rec.Body.String())
	}
}

func rawQRIS(h http.Handler, token string, fields func(*multipart.Writer)) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fields(mw)
	mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/staff/settings/qris", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestQRISBadMerchantLeavesNoOrphanMedia(t *testing.T) {
	h, pool, admin, _ := brandFixture(t)
	img := photo(t, 300, 300, testColor)
	count := func() (n int) {
		pool.QueryRow(context.Background(), `select count(*) from media_objects`).Scan(&n)
		return
	}
	before := count()
	for _, name := range []string{"", strings.Repeat("a", 61), "bad\x00name"} {
		rec := rawQRIS(h, admin, func(mw *multipart.Writer) {
			mw.WriteField("merchant_name", name)
			p, _ := mw.CreateFormFile("file", "q.png")
			p.Write(img)
		})
		if rec.Code != 400 {
			t.Fatalf("name %q = %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if got := count(); got != before {
		t.Fatalf("orphan media: %d -> %d", before, got)
	}
}

var testColor = color.RGBA{10, 20, 200, 255}

func domainTable(code string) domain.Table { return domain.Table{ID: "T", Name: "T", Code: code} }
