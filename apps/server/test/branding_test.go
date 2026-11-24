package test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/color"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

var pngHeader = []byte("\x89PNG\r\n\x1a\n-qris")

const qrisImagePath = "/api/v1/customer/qris-image"

func tablesOf(t *testing.T, app *fiber.App, token string) []map[string]any {
	t.Helper()
	code, body := do(t, app, "GET", "/api/v1/staff/tables", token, "")
	if code != 200 {
		t.Fatalf("tables = %d %s", code, body)
	}
	var out struct {
		Data struct {
			Tables []map[string]any `json:"tables"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.Tables
}

func qrToken(t *testing.T, qrURL any) string {
	t.Helper()
	s, _ := qrURL.(string)
	i := strings.LastIndex(s, "/#/t/")
	if i < 0 {
		t.Fatalf("qr_url = %v", qrURL)
	}
	return s[i+5:]
}

func tableCtx(t *testing.T, app *fiber.App, token string) int {
	code, _ := do(t, app, "GET", "/api/v1/customer/table-contexts/"+token, "", "")
	return code
}

func TestTableQRListAndAdminOnlyMutations(t *testing.T) {
	app, admin, cashier := qaApp(t)
	if code, _ := do(t, app, "GET", "/api/v1/staff/tables", "", ""); code != 401 {
		t.Fatalf("anonymous = %d", code)
	}
	adminList, cashierList := tablesOf(t, app, admin), tablesOf(t, app, cashier)
	if len(adminList) != 1 || len(cashierList) != 1 || adminList[0]["id"] != "T1" || adminList[0]["active"] != true || adminList[0]["version"] != float64(1) {
		t.Fatalf("list = %v", adminList)
	}
	if qrToken(t, adminList[0]["qr_url"]) != "TOKEN1" || !strings.HasPrefix(adminList[0]["qr_url"].(string), "http://example.com/#/t/") {
		t.Fatalf("qr_url = %v", adminList[0]["qr_url"])
	}
	for _, typ := range []string{"table.set_active", "table.regenerate_qr"} {
		if code, body := act1(t, app, cashier, typ, map[string]any{"table_id": "T1", "active": false, "expected_version": 1}); code != 403 {
			t.Fatalf("cashier %s = %d %s", typ, code, body)
		}
	}
	if tablesOf(t, app, admin)[0]["version"] != float64(1) {
		t.Fatal("cashier attempt changed the table")
	}
}

func TestTableRegenerateRejectsOldQRAndInactiveRejectsAll(t *testing.T) {
	app, admin, _ := qaApp(t)
	if tableCtx(t, app, "TOKEN1") != 200 {
		t.Fatal("seed token must resolve")
	}
	code, body := act1(t, app, admin, "table.regenerate_qr", map[string]any{"table_id": "T1", "expected_version": 1})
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
	fresh := qrToken(t, out.Data.QRURL)
	if out.Data.Version != 2 || fresh == "TOKEN1" || len(fresh) < 32 {
		t.Fatalf("regenerated = %+v", out.Data)
	}
	if tableCtx(t, app, "TOKEN1") != 404 || tableCtx(t, app, fresh) != 200 {
		t.Fatal("old token must be rejected, new accepted")
	}
	if got := qrToken(t, tablesOf(t, app, admin)[0]["qr_url"]); got != fresh {
		t.Fatalf("list shows %q, want regenerated token", got)
	}
	// stale version -> 409, no change
	if code, _ := act1(t, app, admin, "table.regenerate_qr", map[string]any{"table_id": "T1", "expected_version": 1}); code != 409 {
		t.Fatalf("stale regenerate = %d", code)
	}
	// deactivate: lookup and new customer session refused; reactivate restores
	if code, body := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "T1", "active": false, "expected_version": 2}); code != 200 {
		t.Fatalf("deactivate = %d %s", code, body)
	}
	if tableCtx(t, app, fresh) != 404 {
		t.Fatal("inactive table QR must be refused")
	}
	if code, _ := do(t, app, "POST", "/api/v1/customer/sessions", "", `{"table_id":"T1"}`); code != 404 {
		t.Fatalf("session on inactive table = %d", code)
	}
	if code, _ := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "T1", "active": true, "expected_version": 2}); code != 409 {
		t.Fatalf("stale set_active = %d", code)
	}
	if code, _ := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "T1", "active": true, "expected_version": 3}); code != 200 || tableCtx(t, app, fresh) != 200 {
		t.Fatal("reactivate must restore the current QR")
	}
	if code, _ := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "NOPE", "active": true, "expected_version": 1}); code != 400 {
		t.Fatalf("unknown table = %d", code)
	}
	if code, _ := act1(t, app, admin, "table.set_active", map[string]any{"table_id": "T1", "expected_version": 4}); code != 400 {
		t.Fatalf("missing active = %d", code)
	}
	audits := count(t, `select count(*) from audit_log where action in ('table.set_active','table.regenerate_qr') and actor_role='admin'`)
	changes := count(t, `select count(*) from change_log where operation in ('table.set_active','table.regenerate_qr')`)
	if audits != 3 || changes != 3 {
		t.Fatalf("audit=%d change_log=%d, want 3 each", audits, changes)
	}
}

func TestLegacyTableWithoutTokenListsNullQRAndMigrationBackfillIsHash(t *testing.T) {
	app, admin, _ := qaApp(t)
	seedTable(t, "LEG") // inserted without qr_token, like a pre-0011 row
	var legacy map[string]any
	for _, row := range tablesOf(t, app, admin) {
		if row["id"] == "LEG" {
			legacy = row
		}
	}
	if legacy == nil || legacy["qr_url"] != nil {
		t.Fatalf("legacy = %v, want qr_url null", legacy)
	}
	if code, body := act1(t, app, admin, "table.regenerate_qr", map[string]any{"table_id": "LEG", "expected_version": 1}); code != 200 || !strings.Contains(body, "/#/t/") {
		t.Fatalf("regenerate legacy = %d %s", code, body)
	}
	// token and hash can never disagree (check constraint)
	if err := db.Exec(`update cafe_tables set qr_token='x' where id='T1'`).Error; err == nil {
		t.Fatal("qr_token not matching qr_token_hash must be rejected")
	}
}

// Opsi A: admin creates a table without sending id or code; the server mints both.
func TestTableUpsertCreatesWithoutIDOrCode(t *testing.T) {
	app, admin, cashier := qaApp(t)
	code, body := act1(t, app, admin, "table.upsert", map[string]any{"name": "Meja Baru"})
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
	fresh := qrToken(t, *out.Data.QRURL)
	if len(fresh) != 48 || tableCtx(t, app, fresh) != 200 {
		t.Fatalf("generated token = %q", fresh)
	}
	if code, _ := act1(t, app, cashier, "table.upsert", map[string]any{"name": "Meja Kasir"}); code != 403 {
		t.Fatalf("cashier create = %d", code)
	}
	var found map[string]any
	for _, row := range tablesOf(t, app, admin) {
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
	app, admin, cashier := qaApp(t)
	before := qrToken(t, tablesOf(t, app, admin)[0]["qr_url"])
	if code, _ := act1(t, app, cashier, "table.upsert", map[string]any{"table_id": "T1", "name": "Meja Renamed"}); code != 403 {
		t.Fatalf("cashier update = %d", code)
	}
	code, body := act1(t, app, admin, "table.upsert", map[string]any{"table_id": "T1", "name": "Meja Renamed", "version": 1})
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
	if out.Data.Version != 2 || qrToken(t, out.Data.QRURL) != before {
		t.Fatalf("rename result = %+v, token before %q", out.Data, before)
	}
	if tableCtx(t, app, before) != 200 {
		t.Fatal("old QR stopped resolving after rename")
	}
	var persisted string
	if err := db.Raw(`select coalesce(string_agg(payload::text,' '),'') from change_log`).Scan(&persisted).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(persisted, before) || strings.Contains(persisted, "qr_url") {
		t.Fatalf("rename leaked token into change_log: %.200s", persisted)
	}
}

func TestTableUpsertValidationAndDistinctIDs(t *testing.T) {
	app, admin, _ := qaApp(t)
	if code, _ := act1(t, app, admin, "table.upsert", map[string]any{"name": "  "}); code != 400 {
		t.Fatalf("blank name = %d", code)
	}
	var ids []string
	for i := 0; i < 2; i++ {
		code, body := act1(t, app, admin, "table.upsert", map[string]any{"name": fmt.Sprintf("Meja Dup %d", i)})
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

// Exact bodies the Android app sends (BrandingJson.upsertPayload): create then rename must work end to end.
func TestTableUpsertAcceptsAndroidPayloads(t *testing.T) {
	app, admin, _ := qaApp(t)
	code, body := act1(t, app, admin, "table.upsert", map[string]any{"table_id": "", "name": "Teras 3", "code": "", "active": true, "version": 0})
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
	code, body = act1(t, app, admin, "table.upsert", map[string]any{"table_id": out.Data.ID, "name": "Teras Tiga", "code": "", "active": true, "version": out.Data.Version})
	var re struct {
		Data struct {
			ID    string `json:"id"`
			QRURL string `json:"qr_url"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(body), &re)
	if code != 200 || re.Data.ID != out.Data.ID || qrToken(t, re.Data.QRURL) != qrToken(t, *out.Data.QRURL) {
		t.Fatalf("android rename = %d %s (must keep id %s and QR)", code, body, out.Data.ID)
	}
	n := 0
	for _, r := range tablesOf(t, app, admin) {
		if r["name"] == "Teras Tiga" || r["name"] == "Teras 3" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("rename created a second table, matches = %d", n)
	}
}

func qrisPost(t *testing.T, app *fiber.App, token, merchant string, file []byte) (int, string) {
	t.Helper()
	var fields [][2]string
	if merchant != "" {
		fields = append(fields, [2]string{"merchant_name", merchant})
	}
	return multipartPost(t, app, "/api/v1/staff/settings/qris", token, fields, "file", file)
}

func guestGet(t *testing.T, app *fiber.App, path string) (int, string, []byte) {
	t.Helper()
	res := request(t, app, "GET", path, "", "")
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header.Get("Content-Type"), b
}

// The old test also placed a customer order and read payment instructions: orders arrive in T104,
// so that part moves there; the guest qris-image endpoint is asserted here.
func TestQRISSettingAdminUploadAndFallback(t *testing.T) {
	t.Setenv("QRIS_MERCHANT_NAME", "")
	t.Setenv("QRIS_IMAGE_FILE", "")
	app, admin, cashier := qaApp(t)
	red, blue := photo(t, 300, 300, color.RGBA{200, 0, 0, 255}), photo(t, 320, 320, color.RGBA{0, 0, 200, 255})

	if code, _ := do(t, app, "GET", "/api/v1/staff/settings/qris", "", ""); code != 401 {
		t.Fatalf("anonymous get = %d", code)
	}
	for _, token := range []string{admin, cashier} {
		code, body := do(t, app, "GET", "/api/v1/staff/settings/qris", token, "")
		if code != 200 || !strings.Contains(body, `"source":"none"`) || !strings.Contains(body, `"configured":false`) {
			t.Fatalf("empty get = %d %s", code, body)
		}
	}
	if code, _ := qrisPost(t, app, cashier, "Kafe", red); code != 403 {
		t.Fatalf("cashier upload = %d", code)
	}
	if code, _ := qrisPost(t, app, "", "Kafe", red); code != 401 {
		t.Fatalf("anonymous upload = %d", code)
	}
	if code, _ := qrisPost(t, app, admin, "Kafe", []byte("<script>x</script>")); code != 415 {
		t.Fatalf("html as png = %d", code)
	}
	if code, _ := qrisPost(t, app, admin, "Kafe", append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte("x"), 100)...)); code != 415 {
		t.Fatalf("fake png = %d", code)
	}
	if code, _ := qrisPost(t, app, admin, "Kafe", bytes.Repeat([]byte("x"), 3<<20)); code != 413 {
		t.Fatalf("3MiB = %d", code)
	}
	if code, _ := qrisPost(t, app, admin, "Kafe", nil); code != 400 {
		t.Fatalf("no file = %d", code)
	}
	if code, _ := qrisPost(t, app, admin, "", red); code != 400 {
		t.Fatalf("first save without merchant = %d", code)
	}
	if code, _ := qrisPost(t, app, admin, strings.Repeat("a", 61), red); code != 400 {
		t.Fatalf("long merchant = %d", code)
	}
	if n := count(t, `select count(*) from qris_settings`); n != 0 {
		t.Fatal("rejected uploads must not create a setting")
	}

	code, body := qrisPost(t, app, admin, "Kafe Satu", red)
	if code != 200 || !strings.Contains(body, `"source":"db"`) || !strings.Contains(body, `"revision":1`) {
		t.Fatalf("upload = %d %s", code, body)
	}
	var first struct {
		Data struct {
			MediaID string `json:"media_id"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(body), &first)
	c1, ct1, img1 := guestGet(t, app, qrisImagePath)
	if c1 != 200 || ct1 != "image/jpeg" || len(img1) == 0 {
		t.Fatalf("image = %d %s", c1, ct1)
	}

	// replace: name kept when omitted, revision 2, image changes, old becomes orphan, audit by admin
	code, body = qrisPost(t, app, admin, "", blue)
	if code != 200 || !strings.Contains(body, `"revision":2`) || !strings.Contains(body, `"merchant_name":"Kafe Satu"`) {
		t.Fatalf("replace = %d %s", code, body)
	}
	c2, _, img2 := guestGet(t, app, qrisImagePath)
	if c2 != 200 || bytes.Equal(img1, img2) {
		t.Fatal("new orders must show the new image")
	}
	var status string
	db.Raw(`select status from media_objects where id=?`, first.Data.MediaID).Scan(&status)
	if status != "orphan" {
		t.Fatalf("old image status = %q, want orphan", status)
	}
	audits := count(t, `select count(*) from audit_log where action='settings.set_qris' and actor_id='admin'`)
	changes := count(t, `select count(*) from change_log where operation='settings.set_qris'`)
	if audits != 2 || changes != 2 {
		t.Fatalf("audit=%d change=%d", audits, changes)
	}
	// re-uploading the same picture does not orphan the live one
	if code, body := qrisPost(t, app, admin, "", blue); code != 200 {
		t.Fatal(body)
	}
	if n := count(t, `select count(*) from media_objects where status='orphan'`); n != 1 {
		t.Fatalf("orphans = %d, want only the red image", n)
	}
}

func TestQRISEnvIsFallbackOnlyWhileTableEmpty(t *testing.T) {
	file := t.TempDir() + "/qris.png"
	if err := os.WriteFile(file, pngHeader, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("QRIS_MERCHANT_NAME", "Env Kafe")
	t.Setenv("QRIS_IMAGE_FILE", file)
	app, admin, cashier := qaApp(t)
	_, body := do(t, app, "GET", "/api/v1/staff/settings/qris", cashier, "")
	if !strings.Contains(body, `"source":"env"`) || !strings.Contains(body, `"merchant_name":"Env Kafe"`) {
		t.Fatalf("env fallback = %s", body)
	}
	if code, ct, _ := guestGet(t, app, qrisImagePath); code != 200 || ct != "image/png" {
		t.Fatalf("env image = %d %s", code, ct)
	}
	if code, body := qrisPost(t, app, admin, "DB Kafe", photo(t, 200, 200, color.RGBA{1, 2, 3, 255})); code != 200 {
		t.Fatal(body)
	}
	if _, ct, _ := guestGet(t, app, qrisImagePath); ct != "image/jpeg" {
		t.Fatal("saved image must beat env")
	}
}

const defaultTemplate = `{"expected_revision":0,"show_logo":false,"logo_media_id":"","cafe_name":"Kafe","address":"Jl. A\nJl. B","footer":"Terima kasih","show_table_or_name":true,"show_queue":true,"show_cashier":false,"paper_mm":58}`

func putTemplate(t *testing.T, app *fiber.App, token string, patch map[string]any) (int, string) {
	t.Helper()
	var base map[string]any
	json.Unmarshal([]byte(defaultTemplate), &base)
	for k, v := range patch {
		base[k] = v
	}
	b, _ := json.Marshal(base)
	return do(t, app, "PUT", "/api/v1/staff/settings/receipt-template", token, string(b))
}

func TestReceiptTemplateDefaultsRolesValidationAndConflict(t *testing.T) {
	app, admin, cashier := qaApp(t)
	for _, token := range []string{admin, cashier} {
		code, body := do(t, app, "GET", "/api/v1/staff/settings/receipt-template", token, "")
		if code != 200 || !strings.Contains(body, `"revision":0`) || !strings.Contains(body, `"paper_mm":80`) {
			t.Fatalf("default = %d %s", code, body)
		}
	}
	if code, _ := putTemplate(t, app, cashier, nil); code != 403 {
		t.Fatalf("cashier put = %d", code)
	}
	if code, _ := do(t, app, "PUT", "/api/v1/staff/settings/receipt-template", "", defaultTemplate); code != 401 {
		t.Fatalf("anonymous put = %d", code)
	}
	bad := []map[string]any{
		{"paper_mm": 70}, {"cafe_name": ""}, {"cafe_name": strings.Repeat("a", 41)},
		{"address": strings.Repeat("a", 41)}, {"address": "1\n2\n3\n4\n5"}, {"footer": strings.Repeat("a", 201)},
		{"show_logo": true}, {"logo_media_id": strings.Repeat("0", 64)}, {"logo_media_id": "zz"}, {"cafe_name": "a\x00b"},
	}
	for i, patch := range bad {
		if code, body := putTemplate(t, app, admin, patch); code != 400 {
			t.Fatalf("bad[%d] %v = %d %s", i, patch, code, body)
		}
	}
	if code, _ := do(t, app, "PUT", "/api/v1/staff/settings/receipt-template", admin, `{"paper_mm":58}`); code != 400 {
		t.Fatalf("missing fields = %d", code)
	}
	if code, body := putTemplate(t, app, admin, map[string]any{"paper_mm": 80, "cafe_name": strings.Repeat("é", 40), "footer": strings.Repeat("é", 200)}); code != 200 || !strings.Contains(body, `"revision":1`) {
		t.Fatalf("limits (runes) = %d %s", code, body)
	}
	if code, body := putTemplate(t, app, admin, map[string]any{"expected_revision": 0}); code != 409 || !strings.Contains(body, "REVISION_CONFLICT") {
		t.Fatalf("stale = %d %s", code, body)
	}
	code, body := putTemplate(t, app, admin, map[string]any{"expected_revision": 1, "cafe_name": "Kujie", "paper_mm": 80})
	if code != 200 || !strings.Contains(body, `"revision":2`) || !strings.Contains(body, `"updated_by":"admin"`) {
		t.Fatalf("update = %d %s", code, body)
	}
	_, got := do(t, app, "GET", "/api/v1/staff/settings/receipt-template", cashier, "")
	if !strings.Contains(got, `"cafe_name":"Kujie"`) || !strings.Contains(got, `"paper_mm":80`) {
		t.Fatalf("cashier read = %s", got)
	}
	audits := count(t, `select count(*) from audit_log where action='settings.update_receipt_template' and actor_id='admin'`)
	changes := count(t, `select count(*) from change_log where operation='settings.update_receipt_template'`)
	if audits != 2 || changes != 2 {
		t.Fatalf("audit=%d change=%d", audits, changes)
	}
	// sync pull (T106) is not wired yet: the change_log row above is what it will carry.
}

func TestReceiptTemplateLogoLimitAndConcurrentFirstWrite(t *testing.T) {
	app, admin, _ := qaApp(t)
	small := upMedia(t, app, admin, photo(t, 100, 100, color.RGBA{9, 9, 9, 255}))
	if code, body := putTemplate(t, app, admin, map[string]any{"show_logo": true, "logo_media_id": small}); code != 200 || !strings.Contains(body, `/media/`+small+`/card.jpg`) {
		t.Fatalf("logo = %d %s", code, body)
	}
	// pretend a stored photo is over 200 KiB
	big := strings.Repeat("a", 64)
	exec(t, `insert into media_objects(id,mime,bytes,width,height) values(?,'image/png',204801,10,10)`, big)
	if code, _ := putTemplate(t, app, admin, map[string]any{"expected_revision": 1, "show_logo": true, "logo_media_id": big}); code != 400 {
		t.Fatalf("201 KiB logo = %d", code)
	}
	// the in-use logo survives an unrelated catalog edit's orphan sweep
	if code, _ := act1(t, app, admin, "catalog.upsert_category", map[string]any{"category_id": "C9", "name": "X", "active": true, "version": 0}); code != 200 {
		t.Fatal("category")
	}
	var status string
	db.Raw(`select status from media_objects where id=?`, small).Scan(&status)
	if status != "active" {
		t.Fatalf("logo status = %s", status)
	}
}
