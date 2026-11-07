package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thekujie/server/internal/ops"
	"github.com/thekujie/server/internal/postgres"
)

func photo(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func upload(h http.Handler, token, field string, data []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, _ := mw.CreateFormFile(field, "x.png")
	part.Write(data)
	mw.Close()
	req := httptest.NewRequest("POST", "/api/v1/admin/media", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func mediaID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out struct {
		Data struct {
			Media struct {
				ID string `json:"media_id"`
			} `json:"media"`
			ImageURL string `json:"image_url"`
			ThumbURL string `json:"thumb_url"`
		} `json:"data"`
	}
	if rec.Code != 201 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Data.Media.ID) != 64 {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
	}
	if out.Data.ImageURL != "/media/"+out.Data.Media.ID+"/card.jpg" || out.Data.ThumbURL != "/media/"+out.Data.Media.ID+"/thumb.jpg" {
		t.Fatalf("urls = %+v", out.Data)
	}
	return out.Data.Media.ID
}

func catalogItems(t *testing.T, h http.Handler) []map[string]any {
	t.Helper()
	rec := doRequest(t, h, "GET", "/api/v1/customer/catalog", "", "")
	var out struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("catalog = %d %s", rec.Code, rec.Body.String())
	}
	return out.Data.Items
}

func TestMediaUploadIsAdminOnlyAndValidated(t *testing.T) {
	h, admin, cashier := qaFixture(t)
	good := photo(t, 800, 600, color.RGBA{200, 50, 50, 255})
	if rec := upload(h, "", "file", good); rec.Code != 401 {
		t.Errorf("anonymous upload = %d", rec.Code)
	}
	if rec := upload(h, cashier, "file", good); rec.Code != 403 {
		t.Errorf("cashier upload = %d, catalog photos are admin only", rec.Code)
	}
	if rec := upload(h, admin, "other", good); rec.Code != 400 {
		t.Errorf("wrong field name = %d", rec.Code)
	}
	if rec := upload(h, admin, "file", []byte("<script>alert(1)</script>")); rec.Code != 415 {
		t.Errorf("html upload = %d", rec.Code)
	}
	if rec := upload(h, admin, "file", bytes.Repeat([]byte("x"), 3<<20)); rec.Code != 413 {
		t.Errorf("3 MiB upload = %d", rec.Code)
	}
	if rec := doRequest(t, h, "POST", "/api/v1/admin/media", admin, "{}"); rec.Code != 400 {
		t.Errorf("json instead of multipart = %d", rec.Code)
	}
	mediaID(t, upload(h, admin, "file", good))
}

func TestMediaIsServedPubliclyImmutableAndOnlyAsKnownVariants(t *testing.T) {
	h, admin, _ := qaFixture(t)
	id := mediaID(t, upload(h, admin, "file", photo(t, 1000, 500, color.RGBA{10, 120, 10, 255})))
	for _, variant := range []string{"card", "thumb"} {
		rec := doRequest(t, h, "GET", "/media/"+id+"/"+variant+".jpg", "", "")
		if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" ||
			!strings.Contains(rec.Header().Get("Cache-Control"), "immutable") ||
			rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: %d %v", variant, rec.Code, rec.Header())
		}
		if _, _, err := image.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil {
			t.Fatalf("%s is not an image: %v", variant, err)
		}
	}
	for _, path := range []string{
		"/media/" + id + "/original.jpg", "/media/" + id + "/card", "/media/" + id + "/card.png",
		"/media/" + strings.Repeat("0", 64) + "/card.jpg", "/media/..%2f..%2fetc/card.jpg", "/media/x/card.jpg",
	} {
		if rec := doRequest(t, h, "GET", path, "", ""); rec.Code != 404 {
			t.Errorf("%s = %d, want 404", path, rec.Code)
		}
	}
}

func TestCatalogCarriesDescriptionOrderAndPhotoURLs(t *testing.T) {
	h, admin, _ := qaFixture(t)
	id := mediaID(t, upload(h, admin, "file", photo(t, 640, 640, color.RGBA{1, 2, 3, 255})))
	code, body := qaAction(t, h, admin, "catalog.upsert_menu", map[string]any{
		"menu_id": "M2", "category_id": "C1", "work_group_id": "WG1", "name": "Latte", "description": "Susu segar",
		"display_order": 1, "price_rp": 25000, "active": true, "media_id": id, "version": 0})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	byID := map[string]map[string]any{}
	for _, item := range catalogItems(t, h) {
		byID[item["menu_id"].(string)] = item
	}
	m2 := byID["M2"]
	if m2["description"] != "Susu segar" || m2["image_url"] != "/media/"+id+"/card.jpg" || m2["thumb_url"] != "/media/"+id+"/thumb.jpg" {
		t.Fatalf("M2 = %v", m2)
	}
	if byID["M1"]["image_url"] != "" || byID["M1"]["description"] != "" {
		t.Fatalf("an item without a photo must still carry empty fields: %v", byID["M1"])
	}
	// The photo URL must resolve, so a client never renders a broken link.
	if rec := doRequest(t, h, "GET", m2["image_url"].(string), "", ""); rec.Code != 200 {
		t.Fatalf("photo url = %d", rec.Code)
	}
}

func TestMenuRejectsInvalidCatalogConfiguration(t *testing.T) {
	h, admin, cashier := qaFixture(t)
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
		if code, body := qaAction(t, h, admin, "catalog.upsert_menu", p); code != 400 {
			t.Errorf("%s = %d %s", name, code, body)
		}
	}
	if code, _ := qaAction(t, h, cashier, "catalog.upsert_menu", base(func(map[string]any) {})); code != 403 {
		t.Errorf("cashier edit = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "catalog.upsert_option_group", map[string]any{"group_id": "G", "name": "", "min": 0, "max": 1, "version": 0}); code != 400 {
		t.Errorf("nameless option group = %d", code)
	}
	if code, _ := qaAction(t, h, admin, "catalog.upsert_category", map[string]any{"category_id": "CZ", "name": "Z", "display_order": -2, "active": true}); code != 400 {
		t.Errorf("negative category order = %d", code)
	}
}

func TestStaleMenuEditIsAConflictAndKeepsNewerPrice(t *testing.T) {
	h, admin, _ := qaFixture(t)
	edit := func(price, version int) int {
		code, _ := qaAction(t, h, admin, "catalog.upsert_menu", map[string]any{"menu_id": "M1", "category_id": "C1", "work_group_id": "WG1", "name": "Es Kopi Susu", "price_rp": price, "active": true, "version": version})
		return code
	}
	if edit(23000, 1) != 200 {
		t.Fatal("first edit")
	}
	if edit(99999, 1) != 409 {
		t.Fatal("a tablet holding the old version must lose")
	}
	if got := catalogItems(t, h)[0]["price_rp"].(float64); got != 23000 {
		t.Fatalf("price = %v", got)
	}
}

func TestReplacingAPhotoOrphansTheOldOneAndCollectionHonoursRetention(t *testing.T) {
	_, pool := newTestAPI(t)
	services := postgres.NewServices(pool, ops.NewMediaStore(t.TempDir()))
	h := NewRouterWithServices(slog.New(slog.NewTextHandler(io.Discard, nil)), services, pool)
	admin := loginAs(t, h, "admin")
	qaSeed(t, h, admin)
	collector := services.Media
	first := mediaID(t, upload(h, admin, "file", photo(t, 300, 300, color.RGBA{9, 9, 9, 255})))
	second := mediaID(t, upload(h, admin, "file", photo(t, 300, 300, color.RGBA{99, 9, 9, 255})))
	attach := func(media string, version int) {
		if code, body := qaAction(t, h, admin, "catalog.upsert_menu", map[string]any{"menu_id": "M1", "category_id": "C1", "work_group_id": "WG1", "name": "Es Kopi Susu", "price_rp": 22000, "active": true, "media_id": media, "version": version}); code != 200 {
			t.Fatalf("attach %d %s", code, body)
		}
	}
	attach(first, 1)
	attach(second, 2)
	for _, id := range []string{first, second} { // both files exist until retention passes
		if rec := doRequest(t, h, "GET", "/media/"+id+"/card.jpg", "", ""); rec.Code != 200 {
			t.Fatalf("%s = %d", id, rec.Code)
		}
	}
	if n, _ := collector.Collect(context.Background(), time.Now()); n != 0 {
		t.Fatalf("collected %d inside retention", n)
	}
	if n, err := collector.Collect(context.Background(), time.Now().Add(8*24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("after retention collected %d, %v", n, err)
	}
	if rec := doRequest(t, h, "GET", "/media/"+first+"/card.jpg", "", ""); rec.Code != 404 {
		t.Fatalf("orphan still served: %d", rec.Code)
	}
	if rec := doRequest(t, h, "GET", "/media/"+second+"/card.jpg", "", ""); rec.Code != 200 {
		t.Fatalf("the photo in use was deleted: %d", rec.Code)
	}
	if got := catalogItems(t, h)[0]["image_url"]; got != "/media/"+second+"/card.jpg" {
		t.Fatalf("catalog = %v", got)
	}
	// Even long after retention, a staged upload nobody used goes but the attached one stays.
	if n, _ := collector.Collect(context.Background(), time.Now().Add(365*24*time.Hour)); n != 0 {
		t.Fatalf("collected an attached photo: %d", n)
	}
}

func TestConcurrentUploadsOfOnePhotoStoreItOnce(t *testing.T) {
	h, admin, _ := qaFixture(t)
	data := photo(t, 500, 500, color.RGBA{77, 77, 7, 255})
	ids := make([]string, 12)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := upload(h, admin, "file", data)
			if rec.Code != 201 {
				t.Errorf("upload %d = %d %s", i, rec.Code, rec.Body.String())
				return
			}
			ids[i] = mediaID(t, rec)
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("ids differ: %v", ids)
		}
	}
	if rec := doRequest(t, h, "GET", "/media/"+ids[0]+"/card.jpg", "", ""); rec.Code != 200 {
		t.Fatalf("served = %d", rec.Code)
	}
}
