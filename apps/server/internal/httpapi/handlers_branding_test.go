package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func brandFixture(t *testing.T) (http.Handler, *pgxpool.Pool, string, string) {
	t.Helper()
	h, pool := newTestAPI(t)
	admin, cashier := loginAs(t, h, "admin"), loginAs(t, h, "cashier")
	qaSeed(t, h, admin)
	return h, pool, admin, cashier
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func tablesOf(t *testing.T, h http.Handler, token string) []map[string]any {
	t.Helper()
	rec := doRequest(t, h, "GET", "/api/v1/staff/tables", token, "")
	if rec.Code != 200 {
		t.Fatalf("tables = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			Tables []map[string]any `json:"tables"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.Tables
}

func tokenOf(t *testing.T, qrURL any) string {
	t.Helper()
	s, _ := qrURL.(string)
	i := strings.LastIndex(s, "/#/t/")
	if i < 0 {
		t.Fatalf("qr_url = %v", qrURL)
	}
	return s[i+5:]
}

func tableCtx(t *testing.T, h http.Handler, token string) int {
	return doRequest(t, h, "GET", "/api/v1/customer/table-contexts/"+token, "", "").Code
}

func TestTableQRListAndAdminOnlyMutations(t *testing.T) {
	h, _, admin, cashier := brandFixture(t)
	if rec := doRequest(t, h, "GET", "/api/v1/staff/tables", "", ""); rec.Code != 401 {
		t.Fatalf("anonymous = %d", rec.Code)
	}
	adminList, cashierList := tablesOf(t, h, admin), tablesOf(t, h, cashier)
	if len(adminList) != 1 || len(cashierList) != 1 || adminList[0]["id"] != "T1" || adminList[0]["active"] != true || adminList[0]["version"] != float64(1) {
		t.Fatalf("list = %v", adminList)
	}
	if tokenOf(t, adminList[0]["qr_url"]) != "TOKEN1" || !strings.HasPrefix(adminList[0]["qr_url"].(string), "http://example.com/#/t/") {
		t.Fatalf("qr_url = %v", adminList[0]["qr_url"])
	}
	for _, typ := range []string{"table.set_active", "table.regenerate_qr"} {
		if code, body := qaAction(t, h, cashier, typ, map[string]any{"table_id": "T1", "active": false, "expected_version": 1}); code != 403 {
			t.Fatalf("cashier %s = %d %s", typ, code, body)
		}
	}
	if tablesOf(t, h, admin)[0]["version"] != float64(1) {
		t.Fatal("cashier attempt changed the table")
	}
}

func TestTableRegenerateRejectsOldQRAndInactiveRejectsAll(t *testing.T) {
	h, pool, admin, _ := brandFixture(t)
	if tableCtx(t, h, "TOKEN1") != 200 {
		t.Fatal("seed token must resolve")
	}
	code, body := qaAction(t, h, admin, "table.regenerate_qr", map[string]any{"table_id": "T1", "expected_version": 1})
	if code != 200 {
		t.Fatalf("regenerate = %d %s", code, body)
	}
	var out struct {
		Data struct {
			QRURL   string `json:"qr_url"`
			Version int64  `json:"version"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(body), &out)
	fresh := tokenOf(t, out.Data.QRURL)
	if out.Data.Version != 2 || fresh == "TOKEN1" || len(fresh) < 32 {
		t.Fatalf("regenerated = %+v", out.Data)
	}
	if tableCtx(t, h, "TOKEN1") != 404 || tableCtx(t, h, fresh) != 200 {
		t.Fatal("old token must be rejected, new accepted")
	}
	if got := tokenOf(t, tablesOf(t, h, admin)[0]["qr_url"]); got != fresh {
		t.Fatalf("list shows %q, want regenerated token", got)
	}
	// stale version -> 409, no change
	if code, _ := qaAction(t, h, admin, "table.regenerate_qr", map[string]any{"table_id": "T1", "expected_version": 1}); code != 409 {
		t.Fatalf("stale regenerate = %d", code)
	}
	// deactivate: lookup and new customer session refused; reactivate restores
	if code, body := qaAction(t, h, admin, "table.set_active", map[string]any{"table_id": "T1", "active": false, "expected_version": 2}); code != 200 {
		t.Fatalf("deactivate = %d %s", code, body)
	}
	if tableCtx(t, h, fresh) != 404 {
		t.Fatal("inactive table QR must be refused")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	if rec.Code != 404 {
		t.Fatalf("session on inactive table = %d", rec.Code)
	}
	if code, _ := qaAction(t, h, admin, "table.set_active", map[string]any{"table_id": "T1", "active": true, "expected_version": 2}); code != 409 {
		t.Fatalf("stale set_active = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "table.set_active", map[string]any{"table_id": "T1", "active": true, "expected_version": 3}); code != 200 || tableCtx(t, h, fresh) != 200 {
		t.Fatal("reactivate must restore the current QR")
	}
	if code, _ := qaAction(t, h, admin, "table.set_active", map[string]any{"table_id": "NOPE", "active": true, "expected_version": 1}); code != 400 {
		t.Fatalf("unknown table = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "table.set_active", map[string]any{"table_id": "T1", "expected_version": 4}); code != 400 {
		t.Fatalf("missing active = %d", code)
	}
	var audits, changes int
	pool.QueryRow(context.Background(), `select count(*) from audit_log where action in ('table.set_active','table.regenerate_qr') and actor_role='admin'`).Scan(&audits)
	pool.QueryRow(context.Background(), `select count(*) from change_log where operation in ('table.set_active','table.regenerate_qr')`).Scan(&changes)
	if audits != 3 || changes != 3 {
		t.Fatalf("audit=%d change_log=%d, want 3 each", audits, changes)
	}
}

func TestLegacyTableWithoutTokenListsNullQRAndMigrationBackfillIsHash(t *testing.T) {
	h, pool, admin, _ := brandFixture(t)
	seedTable(t, pool, "LEG") // inserted without qr_token, like a pre-0011 row
	var legacy map[string]any
	for _, row := range tablesOf(t, h, admin) {
		if row["id"] == "LEG" {
			legacy = row
		}
	}
	if legacy == nil || legacy["qr_url"] != nil {
		t.Fatalf("legacy = %v, want qr_url null", legacy)
	}
	if code, body := qaAction(t, h, admin, "table.regenerate_qr", map[string]any{"table_id": "LEG", "expected_version": 1}); code != 200 || !strings.Contains(body, "/#/t/") {
		t.Fatalf("regenerate legacy = %d %s", code, body)
	}
	// token and hash can never disagree (check constraint)
	if _, err := pool.Exec(context.Background(), `update cafe_tables set qr_token='x' where id='T1'`); err == nil {
		t.Fatal("qr_token not matching qr_token_hash must be rejected")
	}
}

// Opsi A: admin creates a table without sending id or code; the server mints both.
func TestTableUpsertCreatesWithoutIDOrCode(t *testing.T) {
	h, _, admin, cashier := brandFixture(t)
	code, body := qaAction(t, h, admin, "table.upsert", map[string]any{"name": "Meja Baru"})
	if code != 200 {
		t.Fatalf("create = %d %s", code, body)
	}
	var out struct {
		Data struct {
			ID      string  `json:"id"`
			Name    string  `json:"name"`
			Active  bool    `json:"active"`
			QRURL   *string `json:"qr_url"`
			Version int64   `json:"version"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.Data.ID, "table-") || out.Data.Version != 1 || !out.Data.Active || out.Data.QRURL == nil {
		t.Fatalf("create result = %+v", out.Data)
	}
	fresh := tokenOf(t, *out.Data.QRURL)
	if len(fresh) != 48 || tableCtx(t, h, fresh) != 200 {
		t.Fatalf("generated token = %q", fresh)
	}
	if code, _ := qaAction(t, h, cashier, "table.upsert", map[string]any{"name": "Meja Kasir"}); code != 403 {
		t.Fatalf("cashier create = %d", code)
	}
	var found map[string]any
	for _, row := range tablesOf(t, h, admin) {
		if row["id"] == out.Data.ID {
			found = row
		}
	}
	if found == nil || found["active"] != true || found["name"] != "Meja Baru" {
		t.Fatalf("list after create = %v", found)
	}
}

// Renaming without a code must keep the printed QR resolving and bump version.
func TestTableUpsertRenameKeepsQRToken(t *testing.T) {
	h, pool, admin, cashier := brandFixture(t)
	before := tokenOf(t, tablesOf(t, h, admin)[0]["qr_url"])
	if code, _ := qaAction(t, h, cashier, "table.upsert", map[string]any{"table_id": "T1", "name": "Meja Renamed"}); code != 403 {
		t.Fatalf("cashier update = %d", code)
	}
	code, body := qaAction(t, h, admin, "table.upsert", map[string]any{"table_id": "T1", "name": "Meja Renamed", "version": 1})
	if code != 200 {
		t.Fatalf("rename = %d %s", code, body)
	}
	var out struct {
		Data struct {
			QRURL   string `json:"qr_url"`
			Version int64  `json:"version"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(body), &out)
	if out.Data.Version != 2 || tokenOf(t, out.Data.QRURL) != before {
		t.Fatalf("rename result = %+v, token before %q", out.Data, before)
	}
	if tableCtx(t, h, before) != 200 {
		t.Fatal("old QR stopped resolving after rename")
	}
	var persisted string
	if err := pool.QueryRow(context.Background(), `select coalesce(string_agg(payload::text,' '),'') from change_log`).Scan(&persisted); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(persisted, before) || strings.Contains(persisted, "qr_url") {
		t.Fatalf("rename leaked token into change_log: %.200s", persisted)
	}
}

func TestTableUpsertValidationAndDistinctIDs(t *testing.T) {
	h, _, admin, _ := brandFixture(t)
	if code, _ := qaAction(t, h, admin, "table.upsert", map[string]any{"name": "  "}); code != 400 {
		t.Fatalf("blank name = %d", code)
	}
	var ids []string
	for i := 0; i < 2; i++ {
		code, body := qaAction(t, h, admin, "table.upsert", map[string]any{"name": fmt.Sprintf("Meja Dup %d", i)})
		if code != 200 {
			t.Fatalf("create[%d] = %d %s", i, code, body)
		}
		var out struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		json.Unmarshal([]byte(body), &out)
		ids = append(ids, out.Data.ID)
	}
	if ids[0] == ids[1] {
		t.Fatalf("duplicate ids: %v", ids)
	}
}

func qrisUpload(h http.Handler, token string, merchant string, file []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if merchant != "" {
		mw.WriteField("merchant_name", merchant)
	}
	if file != nil {
		part, _ := mw.CreateFormFile("file", "q.png")
		part.Write(file)
	}
	mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/staff/settings/qris", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestQRISSettingAdminUploadCheckoutAndFallback(t *testing.T) {
	t.Setenv("QRIS_MERCHANT_NAME", "")
	t.Setenv("QRIS_IMAGE_FILE", "")
	h, pool, admin, cashier := brandFixture(t)
	red, blue := photo(t, 300, 300, color.RGBA{200, 0, 0, 255}), photo(t, 320, 320, color.RGBA{0, 0, 200, 255})

	if rec := doRequest(t, h, "GET", "/api/v1/staff/settings/qris", "", ""); rec.Code != 401 {
		t.Fatalf("anonymous get = %d", rec.Code)
	}
	for _, token := range []string{admin, cashier} {
		rec := doRequest(t, h, "GET", "/api/v1/staff/settings/qris", token, "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"source":"none"`) || !strings.Contains(rec.Body.String(), `"configured":false`) {
			t.Fatalf("empty get = %d %s", rec.Code, rec.Body.String())
		}
	}
	if rec := qrisUpload(h, cashier, "Kafe", red); rec.Code != 403 {
		t.Fatalf("cashier upload = %d", rec.Code)
	}
	if rec := qrisUpload(h, "", "Kafe", red); rec.Code != 401 {
		t.Fatalf("anonymous upload = %d", rec.Code)
	}
	// media security reused: fake MIME, html, oversize, no file, no merchant on first save
	if rec := qrisUpload(h, admin, "Kafe", []byte("<script>x</script>")); rec.Code != 415 {
		t.Fatalf("html as png = %d", rec.Code)
	}
	if rec := qrisUpload(h, admin, "Kafe", append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 100)...)); rec.Code != 415 {
		t.Fatalf("fake png = %d", rec.Code)
	}
	if rec := qrisUpload(h, admin, "Kafe", bytes.Repeat([]byte("x"), 3<<20)); rec.Code != 413 {
		t.Fatalf("3MiB = %d", rec.Code)
	}
	if rec := qrisUpload(h, admin, "Kafe", nil); rec.Code != 400 {
		t.Fatalf("no file = %d", rec.Code)
	}
	if rec := qrisUpload(h, admin, "", red); rec.Code != 400 {
		t.Fatalf("first save without merchant = %d", rec.Code)
	}
	if rec := qrisUpload(h, admin, strings.Repeat("a", 61), red); rec.Code != 400 {
		t.Fatalf("long merchant = %d", rec.Code)
	}
	var n int
	pool.QueryRow(context.Background(), `select count(*) from qris_settings`).Scan(&n)
	if n != 0 {
		t.Fatal("rejected uploads must not create a setting")
	}

	rec := qrisUpload(h, admin, "Kafe Satu", red)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"source":"db"`) || !strings.Contains(rec.Body.String(), `"revision":1`) {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	var first struct {
		Data struct {
			MediaID string `json:"media_id"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &first)

	// customer checkout reads the active image
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	cookie := cookiesOf(func() *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
		return r
	}())
	w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "qr-1", guestBasket("qr-1", price, item, 1))
	if w.Code != 201 || !strings.Contains(w.Body.String(), `"merchant_name":"Kafe Satu"`) || !strings.Contains(w.Body.String(), `"qr_url":"/api/v1/customer/qris-image"`) {
		t.Fatalf("checkout = %d %s", w.Code, w.Body.String())
	}
	img1 := guestCall(h, "GET", qrisImagePath, cookie, "", "")
	if img1.Code != 200 || img1.Header().Get("Content-Type") != "image/jpeg" || img1.Body.Len() == 0 {
		t.Fatalf("image = %d %s", img1.Code, img1.Header().Get("Content-Type"))
	}

	// replace: name kept when omitted, revision 2, image changes, old becomes orphan, audit by admin
	rec = qrisUpload(h, admin, "", blue)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revision":2`) || !strings.Contains(rec.Body.String(), `"merchant_name":"Kafe Satu"`) {
		t.Fatalf("replace = %d %s", rec.Code, rec.Body.String())
	}
	img2 := guestCall(h, "GET", qrisImagePath, cookie, "", "")
	if img2.Code != 200 || bytes.Equal(img1.Body.Bytes(), img2.Body.Bytes()) {
		t.Fatal("new orders must show the new image")
	}
	var status string
	pool.QueryRow(context.Background(), `select status from media_objects where id=$1`, first.Data.MediaID).Scan(&status)
	if status != "orphan" {
		t.Fatalf("old image status = %q, want orphan", status)
	}
	var audits, changes int
	pool.QueryRow(context.Background(), `select count(*) from audit_log where action='settings.set_qris' and actor_id='admin'`).Scan(&audits)
	pool.QueryRow(context.Background(), `select count(*) from change_log where operation='settings.set_qris'`).Scan(&changes)
	if audits != 2 || changes != 2 {
		t.Fatalf("audit=%d change=%d", audits, changes)
	}
	// re-uploading the same picture does not orphan the live one
	if rec := qrisUpload(h, admin, "", blue); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	pool.QueryRow(context.Background(), `select count(*) from media_objects where status='orphan'`).Scan(&n)
	if n != 1 {
		t.Fatalf("orphans = %d, want only the red image", n)
	}
}

func TestQRISEnvIsFallbackOnlyWhileTableEmpty(t *testing.T) {
	file := t.TempDir() + "/qris.png"
	writeFile(t, file, pngHeader)
	t.Setenv("QRIS_MERCHANT_NAME", "Env Kafe")
	t.Setenv("QRIS_IMAGE_FILE", file)
	h, _, admin, cashier := brandFixture(t)
	rec := doRequest(t, h, "GET", "/api/v1/staff/settings/qris", cashier, "")
	if !strings.Contains(rec.Body.String(), `"source":"env"`) || !strings.Contains(rec.Body.String(), `"merchant_name":"Env Kafe"`) {
		t.Fatalf("env fallback = %s", rec.Body.String())
	}
	if img := guestCall(h, "GET", qrisImagePath, "", "", ""); img.Code != 200 || img.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("env image = %d", img.Code)
	}
	if rec := qrisUpload(h, admin, "DB Kafe", photo(t, 200, 200, color.RGBA{1, 2, 3, 255})); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	if img := guestCall(h, "GET", qrisImagePath, "", "", ""); img.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal("saved image must beat env")
	}
}

const defaultTemplate = `{"expected_revision":0,"show_logo":false,"logo_media_id":"","cafe_name":"Kafe","address":"Jl. A\nJl. B","footer":"Terima kasih","show_table_or_name":true,"show_queue":true,"show_cashier":false,"paper_mm":58}`

func putTemplate(t *testing.T, h http.Handler, token string, patch map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	var base map[string]any
	json.Unmarshal([]byte(defaultTemplate), &base)
	for k, v := range patch {
		base[k] = v
	}
	b, _ := json.Marshal(base)
	return doRequest(t, h, "PUT", "/api/v1/staff/settings/receipt-template", token, string(b))
}

func TestReceiptTemplateDefaultsRolesValidationAndConflict(t *testing.T) {
	h, pool, admin, cashier := brandFixture(t)
	for _, token := range []string{admin, cashier} {
		rec := doRequest(t, h, "GET", "/api/v1/staff/settings/receipt-template", token, "")
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revision":0`) || !strings.Contains(rec.Body.String(), `"paper_mm":80`) {
			t.Fatalf("default = %d %s", rec.Code, rec.Body.String())
		}
	}
	if rec := putTemplate(t, h, cashier, nil); rec.Code != 403 {
		t.Fatalf("cashier put = %d", rec.Code)
	}
	if rec := doRequest(t, h, "PUT", "/api/v1/staff/settings/receipt-template", "", defaultTemplate); rec.Code != 401 {
		t.Fatalf("anonymous put = %d", rec.Code)
	}
	bad := []map[string]any{
		{"paper_mm": 70}, {"cafe_name": ""}, {"cafe_name": strings.Repeat("a", 41)},
		{"address": strings.Repeat("a", 41)}, {"address": "1\n2\n3\n4\n5"}, {"footer": strings.Repeat("a", 201)},
		{"show_logo": true}, {"logo_media_id": strings.Repeat("0", 64)}, {"logo_media_id": "zz"}, {"cafe_name": "a\x00b"},
	}
	for i, patch := range bad {
		if rec := putTemplate(t, h, admin, patch); rec.Code != 400 {
			t.Fatalf("bad[%d] %v = %d %s", i, patch, rec.Code, rec.Body.String())
		}
	}
	if rec := doRequest(t, h, "PUT", "/api/v1/staff/settings/receipt-template", admin, `{"paper_mm":58}`); rec.Code != 400 {
		t.Fatalf("missing fields = %d", rec.Code)
	}
	if rec := putTemplate(t, h, admin, map[string]any{"paper_mm": 80, "cafe_name": strings.Repeat("é", 40), "footer": strings.Repeat("é", 200)}); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revision":1`) {
		t.Fatalf("limits (runes) = %d %s", rec.Code, rec.Body.String())
	}
	if rec := putTemplate(t, h, admin, map[string]any{"expected_revision": 0}); rec.Code != 409 || !strings.Contains(rec.Body.String(), "REVISION_CONFLICT") {
		t.Fatalf("stale = %d %s", rec.Code, rec.Body.String())
	}
	rec := putTemplate(t, h, admin, map[string]any{"expected_revision": 1, "cafe_name": "Kujie", "paper_mm": 80})
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"revision":2`) || !strings.Contains(rec.Body.String(), `"updated_by":"admin"`) {
		t.Fatalf("update = %d %s", rec.Code, rec.Body.String())
	}
	got := doRequest(t, h, "GET", "/api/v1/staff/settings/receipt-template", cashier, "")
	if !strings.Contains(got.Body.String(), `"cafe_name":"Kujie"`) || !strings.Contains(got.Body.String(), `"paper_mm":80`) {
		t.Fatalf("cashier read = %s", got.Body.String())
	}
	var audits, changes int
	pool.QueryRow(context.Background(), `select count(*) from audit_log where action='settings.update_receipt_template' and actor_id='admin'`).Scan(&audits)
	pool.QueryRow(context.Background(), `select count(*) from change_log where operation='settings.update_receipt_template'`).Scan(&changes)
	if audits != 2 || changes != 2 {
		t.Fatalf("audit=%d change=%d", audits, changes)
	}
	// sync pull carries it
	sync := doRequest(t, h, "GET", "/api/v1/sync/changes", cashier, "")
	if !strings.Contains(sync.Body.String(), "settings.update_receipt_template") {
		t.Fatalf("sync lacks template change: %s", sync.Body.String())
	}
}

func TestReceiptTemplateLogoLimitAndConcurrentFirstWrite(t *testing.T) {
	h, pool, admin, _ := brandFixture(t)
	small := mediaID(t, upload(h, admin, "file", photo(t, 100, 100, color.RGBA{9, 9, 9, 255})))
	if rec := putTemplate(t, h, admin, map[string]any{"show_logo": true, "logo_media_id": small}); rec.Code != 200 || !strings.Contains(rec.Body.String(), `/media/`+small+`/card.jpg`) {
		t.Fatalf("logo = %d %s", rec.Code, rec.Body.String())
	}
	// pretend a stored photo is over 200 KiB
	big := strings.Repeat("a", 64)
	if _, err := pool.Exec(context.Background(), `insert into media_objects(id,mime,bytes,width,height) values($1,'image/png',204801,10,10)`, big); err != nil {
		t.Fatal(err)
	}
	if rec := putTemplate(t, h, admin, map[string]any{"expected_revision": 1, "show_logo": true, "logo_media_id": big}); rec.Code != 400 {
		t.Fatalf("201 KiB logo = %d", rec.Code)
	}
	// the in-use logo survives an unrelated menu edit's orphan sweep
	if code, _ := qaAction(t, h, admin, "catalog.upsert_category", map[string]any{"category_id": "C9", "name": "X", "active": true, "version": 0}); code != 200 {
		t.Fatal("category")
	}
	var status string
	pool.QueryRow(context.Background(), `select status from media_objects where id=$1`, small).Scan(&status)
	if status != "active" {
		t.Fatalf("logo status = %s", status)
	}
}

// Exact bodies the Android app sends (BrandingJson.upsertPayload): create then rename must work end to end.
func TestTableUpsertAcceptsAndroidPayloads(t *testing.T) {
	h, _, admin, _ := brandFixture(t)
	code, body := qaAction(t, h, admin, "table.upsert", map[string]any{"table_id": "", "name": "Teras 3", "code": "", "active": true, "version": 0})
	var out struct {
		Data struct {
			ID      string  `json:"id"`
			QRURL   *string `json:"qr_url"`
			Version int64   `json:"version"`
		} `json:"data"`
	}
	if json.Unmarshal([]byte(body), &out); code != 200 || out.Data.QRURL == nil {
		t.Fatalf("android create = %d %s", code, body)
	}
	code, body = qaAction(t, h, admin, "table.upsert", map[string]any{"table_id": out.Data.ID, "name": "Teras Tiga", "code": "", "active": true, "version": out.Data.Version})
	var re struct {
		Data struct {
			ID    string `json:"id"`
			QRURL string `json:"qr_url"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(body), &re)
	if code != 200 || re.Data.ID != out.Data.ID || tokenOf(t, re.Data.QRURL) != tokenOf(t, *out.Data.QRURL) {
		t.Fatalf("android rename = %d %s (must keep id %s and QR)", code, body, out.Data.ID)
	}
	n := 0
	for _, r := range tablesOf(t, h, admin) {
		if r["name"] == "Teras Tiga" || r["name"] == "Teras 3" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("rename created a second table, matches = %d", n)
	}
}
