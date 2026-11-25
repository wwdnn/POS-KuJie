package test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func seedCatalog(t *testing.T) {
	t.Helper()
	exec(t, `insert into menu_categories(id,name,display_order,active,version) values ('c1','Kopi',1,true,1)`)
	exec(t, `insert into work_groups(id,name,active,version) values ('bar','Bar',true,1)`)
	exec(t, `insert into ticket_template(group_id,title,footer,revision,updated_by) values ('bar','Bar','',1,'system') on conflict do nothing`)
	exec(t, `insert into menu_items(id,category_id,work_group_id,name,description,display_order,price_rp,active,available,version) values ('m1','c1','bar','Latte','',1,25000,true,true,1)`)
}

func act(t *testing.T, app *fiber.App, token, id, typ, payload string) (int, string) {
	t.Helper()
	return do(t, app, "POST", "/api/v1/staff/actions", token, fmt.Sprintf(`{"action_id":%q,"type":%q,"payload":%s}`, id, typ, payload))
}

func pngBytes(t *testing.T, w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := 0; x < w; x++ {
		img.Set(x, 0, color.RGBA{uint8(x), 9, 9, 255})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func upload(t *testing.T, app *fiber.App, path, token string, fields [][2]string, file []byte) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		mw.WriteField(f[0], f[1])
	}
	if file != nil {
		p, _ := mw.CreateFormFile("file", "a.png")
		p.Write(file)
	}

	mw.Close()
	r := httptest.NewRequest("POST", path, &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Authorization", "Bearer "+token)
	res, err := app.Test(r, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func TestCatalogGzipOnlyOnCatalogPath(t *testing.T) {
	app := newApp(t)
	seedCatalog(t)
	get := func(path string, enc string) *http.Response {
		return request(t, app, "GET", path, "", "", func(r *http.Request) {
			if enc != "" {
				r.Header.Set("Accept-Encoding", enc)
			}
		})
	}
	plain := get("/api/v1/customer/catalog", "")
	pb, _ := io.ReadAll(plain.Body)
	if plain.Header.Get("Content-Encoding") != "" || !strings.Contains(string(pb), "Latte") {
		t.Fatalf("plain: %q %s", plain.Header.Get("Content-Encoding"), pb)
	}
	gz := get("/api/v1/customer/catalog", "gzip")

	if gz.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("catalog not gzipped")
	}
	zr, err := gzip.NewReader(gz.Body)
	if err != nil {
		t.Fatal(err)
	}
	zb, _ := io.ReadAll(zr)
	var a, b map[string]any
	json.Unmarshal(pb, &a)
	json.Unmarshal(zb, &b)
	if fmt.Sprint(a["data"]) != fmt.Sprint(b["data"]) {
		t.Fatal("gzip body differs")
	}
	other := get("/api/v1/customer/service-status", "gzip")
	if other.Header.Get("Content-Encoding") != "" {
		t.Fatal("service-status must not be gzipped")
	}
}

func TestServiceStatusPollTakesNoLock(t *testing.T) {
	app := newApp(t)
	// hold the settings row lock like a concurrent admin edit; the poll must still answer
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec(`select 1 from cash_settings where id=true for update`).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`select 1 from publication_state for update`).Error; err != nil {
		t.Fatal(err)
	}

	done := make(chan string, 1)
	go func() {
		_, body := do(t, app, "GET", "/api/v1/customer/service-status", "", "")
		done <- body
	}()
	body := <-done
	if !strings.Contains(body, `"takeaway_fee_rp":2000`) || !strings.Contains(body, `"ordering_open":false`) || !strings.Contains(body, `"status":"closed"`) {
		t.Fatalf("status = %s", body)
	}
}

func TestActionIdempotencyVersionConflictAndRoles(t *testing.T) {
	app := newApp(t)
	seedCatalog(t)
	admin, cashier := loginAsBoth(t, app)
	menu := `{"menu_id":"m2","display_order":0,"category_id":"c1","work_group_id":"bar","name":"Mocha","price_rp":30000,"active":true,"available":true,"version":0}`
	code, first := act(t, app, admin, "a1", "catalog.upsert_menu", menu)
	if code != 200 {
		t.Fatalf("upsert = %d %s", code, first)
	}
	code, replay := act(t, app, admin, "a1", "catalog.upsert_menu", menu)
	var f, r struct{ Data json.RawMessage }
	json.Unmarshal([]byte(first), &f)

	json.Unmarshal([]byte(replay), &r)
	var fm, rm map[string]any
	json.Unmarshal(f.Data, &fm)
	json.Unmarshal(r.Data, &rm)
	if code != 200 || fmt.Sprint(fm) != fmt.Sprint(rm) {
		t.Fatalf("replay differs: %d %s vs %s", code, f.Data, r.Data)
	}
	if n := count(t, `select count(*) from menu_items where id='m2'`); n != 1 {
		t.Fatalf("menu rows = %d", n)
	}
	if n := count(t, `select count(*) from processed_actions where action_id='a1'`); n != 1 {
		t.Fatalf("processed rows = %d", n)
	}

	if code, _ := act(t, app, admin, "a1", "catalog.upsert_menu", strings.Replace(menu, "Mocha", "Other", 1)); code != 409 {
		t.Fatalf("reused id = %d", code)
	}
	stale := strings.Replace(menu, `"version":0`, `"version":99`, 1)
	if code, body := act(t, app, admin, "a2", "catalog.upsert_menu", stale); code != 409 || !strings.Contains(body, "VERSION_CONFLICT") {
		t.Fatalf("stale = %d %s", code, body)
	}
	if code, _ := act(t, app, cashier, "a3", "catalog.upsert_menu", menu); code != 403 {
		t.Fatalf("cashier = %d", code)
	}
	if code, _ := act(t, app, cashier, "a4", "menu.set_availability", `{"menu_id":"m1","available":false,"expected_version":1}`); code != 200 {
		t.Fatalf("cashier availability = %d", code)
	}

	if code, _ := act(t, app, admin, "a5", "nope.unknown", `{}`); code != 400 {
		t.Fatalf("unknown = %d", code)
	}
	if code, _ := act(t, app, cashier, "a6", "nope.unknown", `{}`); code != 403 {
		t.Fatalf("unknown cashier = %d", code)
	}
	if n := count(t, `select count(*) from change_log`); n != 2 {
		t.Fatalf("change_log = %d", n)
	}
	if n := count(t, `select count(*) from audit_log where action='catalog.upsert_menu'`); n != 1 {
		t.Fatalf("audit = %d", n)
	}
}

func TestTableQRRedactedInLedgerButLiveInReply(t *testing.T) {
	app := newApp(t)
	admin := login(t, app, "admin")
	code, body := act(t, app, admin, "t1", "table.upsert", `{"name":"Meja 9"}`)
	if code != 200 || !strings.Contains(body, `"id"`) {
		t.Fatalf("table.upsert = %d %s", code, body)
	}

	for _, q := range []string{
		`select count(*) from change_log where payload::text like '%qr_url%' or payload::text like '%"code"%'`,
		`select count(*) from processed_actions where response::text like '%qr_url%'`,
		`select count(*) from audit_log where metadata::text like '%qr_url%'`,
	} {
		if n := count(t, q); n != 0 {
			t.Fatalf("secret leaked: %s", q)
		}
	}
	code, list := do(t, app, "GET", "/api/v1/staff/tables", admin, "")
	if code != 200 || !strings.Contains(list, "Meja 9") {
		t.Fatalf("tables = %d %s", code, list)
	}
}

func TestAdminCatalogListsAndRoles(t *testing.T) {
	app := newApp(t)
	seedCatalog(t)
	admin, cashier := loginAsBoth(t, app)
	for _, p := range []string{"categories", "work-groups", "menu-items", "option-groups"} {
		if code, _ := do(t, app, "GET", "/api/v1/admin/catalog/"+p, admin, ""); code != 200 {
			t.Fatalf("%s admin = %d", p, code)
		}
		if code, _ := do(t, app, "GET", "/api/v1/admin/catalog/"+p, cashier, ""); code != 403 {
			t.Fatalf("%s cashier = %d", p, code)
		}
		if code, _ := do(t, app, "GET", "/api/v1/admin/catalog/"+p, "", ""); code != 401 {
			t.Fatalf("%s anon = %d", p, code)
		}
	}
}

func TestMediaUploadServeAndQRIS(t *testing.T) {
	app := newApp(t)
	admin, cashier := loginAsBoth(t, app)
	img := pngBytes(t, 64, 64)
	if code, _ := upload(t, app, "/api/v1/admin/media", cashier, nil, img); code != 403 {
		t.Fatalf("cashier upload = %d", code)
	}
	if code, _ := upload(t, app, "/api/v1/admin/media", admin, nil, []byte("not an image")); code != 415 {
		t.Fatalf("bad image = %d", code)
	}
	code, body := upload(t, app, "/api/v1/admin/media", admin, nil, img)
	if code != 201 {
		t.Fatalf("upload = %d %s", code, body)
	}
	var out struct {
		Data struct {
			ImageURL string `json:"image_url"`
		}
	}
	json.Unmarshal([]byte(body), &out)

	res := request(t, app, "GET", out.Data.ImageURL, "", "")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("serve = %d %v", res.StatusCode, res.Header)
	}
	if code, _ := do(t, app, "GET", "/media/"+strings.Repeat("0", 64)+"/card.jpg", "", ""); code != 404 {
		t.Fatalf("unknown media = %d", code)
	}
	if code, _ := do(t, app, "GET", "/api/v1/customer/qris-image", "", ""); code != 404 {
		t.Fatalf("qris before = %d", code)
	}
	if code, _ := upload(t, app, "/api/v1/staff/settings/qris", cashier, [][2]string{{"merchant_name", "X"}}, img); code != 403 {
		t.Fatalf("cashier qris = %d", code)
	}
	if code, body := upload(t, app, "/api/v1/staff/settings/qris", admin, [][2]string{{"merchant_name", "Kafe"}}, img); code != 200 || !strings.Contains(body, `"source":"db"`) {
		t.Fatalf("qris = %d %s", code, body)
	}
	if res := request(t, app, "GET", "/api/v1/customer/qris-image", "", ""); res.StatusCode != 200 {
		t.Fatalf("qris after = %d", res.StatusCode)
	}
}

func TestSettingsReceiptAndTickets(t *testing.T) {
	app := newApp(t)
	seedCatalog(t)
	admin, cashier := loginAsBoth(t, app)
	if code, body := do(t, app, "GET", "/api/v1/staff/settings", cashier, ""); code != 200 || !strings.Contains(body, "takeaway_fee_rp") {
		t.Fatalf("settings = %d %s", code, body)
	}
	put := `{"cash_rounding_mode":"up","rounding_multiple_rp":500,"takeaway_fee_rp":1000}`
	if code, _ := do(t, app, "PUT", "/api/v1/staff/settings", cashier, put); code != 403 {
		t.Fatalf("cashier put = %d", code)
	}

	if code, body := do(t, app, "PUT", "/api/v1/staff/settings", admin, put); code != 200 || !strings.Contains(body, `"configuration_revision":2`) {
		t.Fatalf("put = %d %s", code, body)
	}
	if code, _ := do(t, app, "PUT", "/api/v1/staff/settings", admin, `{"cash_rounding_mode":"none","rounding_multiple_rp":5,"takeaway_fee_rp":0}`); code != 400 {
		t.Fatalf("invalid = %d", code)
	}
	if code, _ := act(t, app, admin, "r1", "settings.update_rounding", `{"cash_rounding_mode":"down","rounding_multiple_rp":100,"takeaway_fee_rp":0}`); code != 200 {
		t.Fatalf("action rounding = %d", code)
	}
	code, body := do(t, app, "GET", "/api/v1/staff/settings/receipt-template", cashier, "")

	if code != 200 || !strings.Contains(body, "The Kujie") {
		t.Fatalf("receipt default = %d %s", code, body)
	}
	tpl := `{"expected_revision":0,"show_logo":false,"cafe_name":"Kafe","address":"Jl A","footer":"Makasih","show_table_or_name":true,"show_queue":true,"show_cashier":true,"paper_mm":80}`
	if code, _ := do(t, app, "PUT", "/api/v1/staff/settings/receipt-template", cashier, tpl); code != 403 {
		t.Fatalf("cashier receipt = %d", code)
	}
	if code, body := do(t, app, "PUT", "/api/v1/staff/settings/receipt-template", admin, tpl); code != 200 || !strings.Contains(body, `"revision":1`) {
		t.Fatalf("receipt = %d %s", code, body)
	}

	if code, body := do(t, app, "PUT", "/api/v1/staff/settings/receipt-template", admin, tpl); code != 409 || !strings.Contains(body, "REVISION_CONFLICT") {
		t.Fatalf("receipt conflict = %d %s", code, body)
	}
	if code, _ := do(t, app, "GET", "/api/v1/staff/settings/tickets", cashier, ""); code != 200 {
		t.Fatalf("tickets = %d", code)
	}
	if code, body := act(t, app, admin, "g1", "group.ticket_update", `{"group_id":"bar","title":"Bar baru","footer":"","expected_revision":1}`); code != 200 || !strings.Contains(body, `"revision":2`) {
		t.Fatalf("ticket = %d %s", code, body)
	}
	if code, _ := act(t, app, admin, "g2", "group.ticket_update", `{"group_id":"bar","title":"x","footer":"","expected_revision":1}`); code != 409 {
		t.Fatalf("ticket stale = %d", code)
	}
}

// lama: TestCatalogQueryReturnsRepositorySnapshot
func TestCatalogReturnsSnapshotAndEmptyCollectionsAreArrays(t *testing.T) {
	app := newApp(t)
	_, b := do(t, app, "GET", "/api/v1/customer/catalog", "", "")
	for _, key := range []string{`"categories":[]`, `"items":[]`, `"option_groups":[]`} {
		if !strings.Contains(b, key) {
			t.Fatalf("empty catalog lacks %s: %s", key, b)
		}
	}

	seedCatalog(t)
	_, b = do(t, app, "GET", "/api/v1/customer/catalog", "", "")
	var out struct {
		Data struct {
			Items []struct {
				ID        string `json:"menu_id"`
				Name      string `json:"name"`
				Active    bool   `json:"active"`
				Available bool   `json:"available"`
			} `json:"items"`
			OptionGroups []any `json:"option_groups"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(b), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data.Items) != 1 || out.Data.Items[0].ID != "m1" || out.Data.Items[0].Name != "Latte" || !out.Data.Items[0].Active || !out.Data.Items[0].Available || out.Data.OptionGroups == nil {
		t.Fatalf("snapshot = %s", b)
	}
}
