package test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/config"
	"github.com/thekujie/server/internal/gateway/media"
	"github.com/thekujie/server/internal/model"
)

// Smallest WebP cwebp produced for an 8x6 red image.
const tinyWebP = "UklGRjgAAABXRUJQVlA4ICwAAACQAQCdASoIAAYAAgA0JaACdLoAA5gA/vBsr/c1FbFvQ/9pZ/9Sz/6ln+KgAA=="

var actionSeq atomic.Int64

func photo(t *testing.T, w, h int, c color.Color) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// pngClaiming builds a few-dozen-byte PNG whose header claims a huge canvas.
func pngClaiming(w, h uint32) []byte {
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 2
	chunk := append([]byte("IHDR"), ihdr...)
	binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

// multipartPost sends text fields first, then the file part named field (skipped when file is nil).
func multipartPost(t *testing.T, app *fiber.App, path, token string, fields [][2]string, field string, file []byte) (int, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		mw.WriteField(f[0], f[1])
	}
	if file != nil {
		p, _ := mw.CreateFormFile(field, "x.png")
		p.Write(file)
	}
	mw.Close()
	r := httptest.NewRequest("POST", path, &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := app.Test(r, -1)
	if err != nil {
		if strings.Contains(err.Error(), "body size exceeds") { // Fiber refuses past BodyLimit before any handler runs: 413 on the wire
			return 413, err.Error()
		}
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

func uploadMedia(t *testing.T, app *fiber.App, token, field string, data []byte) (int, string) {
	t.Helper()
	return multipartPost(t, app, "/api/v1/admin/media", token, nil, field, data)
}

func mediaID(t *testing.T, code int, body string) string {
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
	if code != 201 || json.Unmarshal([]byte(body), &out) != nil || len(out.Data.Media.ID) != 64 {
		t.Fatalf("upload = %d %s", code, body)
	}
	if out.Data.ImageURL != "/media/"+out.Data.Media.ID+"/card.jpg" || out.Data.ThumbURL != "/media/"+out.Data.Media.ID+"/thumb.jpg" {
		t.Fatalf("urls = %+v", out.Data)
	}
	return out.Data.Media.ID
}

func upMedia(t *testing.T, app *fiber.App, token string, data []byte) string {
	t.Helper()
	code, body := uploadMedia(t, app, token, "file", data)
	return mediaID(t, code, body)
}

func catalogItems(t *testing.T, app *fiber.App) []map[string]any {
	t.Helper()
	code, body := do(t, app, "GET", "/api/v1/customer/catalog", "", "")
	var out struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
		t.Fatalf("catalog = %d %s", code, body)
	}
	return out.Data.Items
}

// act1 sends a staff action with a fresh action id; payload is any JSON value.
func act1(t *testing.T, app *fiber.App, token, typ string, payload any) (int, string) {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return act(t, app, token, "auto-"+strings.ReplaceAll(typ, ".", "-")+"-"+time.Now().Format("150405.000000")+"-"+string(rune('a'+actionSeq.Add(1)%26)), typ, string(raw))
}

// seedQA mirrors the old qaFixture seed through real actions: table T1 (TOKEN1), C1, WG1, M1.
func seedQA(t *testing.T, app *fiber.App, admin string) {
	t.Helper()
	for _, a := range []struct {
		typ     string
		payload map[string]any
	}{
		{"table.upsert", map[string]any{"table_id": "T1", "name": "Meja 1", "code": "TOKEN1", "active": true}},
		{"catalog.upsert_category", map[string]any{"category_id": "C1", "name": "Kopi", "active": true, "version": 0}},
		{"catalog.upsert_work_group", map[string]any{"group_id": "WG1", "name": "Bar", "active": true, "version": 0}},
		{"catalog.upsert_menu", map[string]any{"menu_id": "M1", "category_id": "C1", "work_group_id": "WG1", "name": "Es Kopi Susu", "price_rp": 22000, "active": true, "available": true, "version": 0}},
	} {
		if code, body := act1(t, app, admin, a.typ, a.payload); code != 200 {
			t.Fatalf("seed %s: %d %s", a.typ, code, body)
		}
	}
}

func qaApp(t *testing.T) (app *fiber.App, admin, cashier string) {
	t.Helper()
	app = newApp(t)
	admin, cashier = loginAsBoth(t, app)
	seedQA(t, app, admin)
	return
}

func TestMediaUploadIsAdminOnlyAndValidated(t *testing.T) {
	app, admin, cashier := qaApp(t)
	good := photo(t, 800, 600, color.RGBA{200, 50, 50, 255})
	if code, _ := uploadMedia(t, app, "", "file", good); code != 401 {
		t.Errorf("anonymous upload = %d", code)
	}
	if code, _ := uploadMedia(t, app, cashier, "file", good); code != 403 {
		t.Errorf("cashier upload = %d, catalog photos are admin only", code)
	}
	if code, _ := uploadMedia(t, app, admin, "other", good); code != 400 {
		t.Errorf("wrong field name = %d", code)
	}
	if code, _ := uploadMedia(t, app, admin, "file", []byte("<script>alert(1)</script>")); code != 415 {
		t.Errorf("html upload = %d", code)
	}
	if code, _ := uploadMedia(t, app, admin, "file", bytes.Repeat([]byte("x"), 3<<20)); code != 413 {
		t.Errorf("3 MiB upload = %d", code)
	}
	if code, _ := do(t, app, "POST", "/api/v1/admin/media", admin, "{}"); code != 400 {
		t.Errorf("json instead of multipart = %d", code)
	}
	upMedia(t, app, admin, good)
}

func TestMediaIsServedPubliclyImmutableAndOnlyAsKnownVariants(t *testing.T) {
	app, admin, _ := qaApp(t)
	id := upMedia(t, app, admin, photo(t, 1000, 500, color.RGBA{10, 120, 10, 255}))
	for _, variant := range []string{"card", "thumb"} {
		res := request(t, app, "GET", "/media/"+id+"/"+variant+".jpg", "", "")
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" ||
			!strings.Contains(res.Header.Get("Cache-Control"), "immutable") ||
			res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: %d %v", variant, res.StatusCode, res.Header)
		}
		if _, _, err := image.Decode(bytes.NewReader(b)); err != nil {
			t.Fatalf("%s is not an image: %v", variant, err)
		}
	}
	for _, path := range []string{
		"/media/" + id + "/original.jpg", "/media/" + id + "/card", "/media/" + id + "/card.png",
		"/media/" + strings.Repeat("0", 64) + "/card.jpg", "/media/..%2f..%2fetc/card.jpg", "/media/x/card.jpg",
	} {
		if code, _ := do(t, app, "GET", path, "", ""); code != 404 {
			t.Errorf("%s = %d, want 404", path, code)
		}
	}
}

func TestCatalogCarriesDescriptionOrderAndPhotoURLs(t *testing.T) {
	app, admin, _ := qaApp(t)
	id := upMedia(t, app, admin, photo(t, 640, 640, color.RGBA{1, 2, 3, 255}))
	code, body := act1(t, app, admin, "catalog.upsert_menu", map[string]any{
		"menu_id": "M2", "category_id": "C1", "work_group_id": "WG1", "name": "Latte", "description": "Susu segar",
		"display_order": 1, "price_rp": 25000, "active": true, "media_id": id, "version": 0})
	if code != 200 {
		t.Fatalf("%d %s", code, body)
	}
	byID := map[string]map[string]any{}
	for _, item := range catalogItems(t, app) {
		byID[item["menu_id"].(string)] = item
	}
	m2 := byID["M2"]
	if m2["description"] != "Susu segar" || m2["image_url"] != "/media/"+id+"/card.jpg" || m2["thumb_url"] != "/media/"+id+"/thumb.jpg" {
		t.Fatalf("M2 = %v", m2)
	}
	if byID["M1"]["image_url"] != "" || byID["M1"]["description"] != "" {
		t.Fatalf("an item without a photo must still carry empty fields: %v", byID["M1"])
	}
	if code, _ := do(t, app, "GET", m2["image_url"].(string), "", ""); code != 200 {
		t.Fatalf("photo url = %d", code)
	}
}

func TestReplacingAPhotoOrphansTheOldOneAndCollectionHonoursRetention(t *testing.T) {
	app, admin, _ := qaApp(t)
	collector := config.MediaUseCase
	first := upMedia(t, app, admin, photo(t, 300, 300, color.RGBA{9, 9, 9, 255}))
	second := upMedia(t, app, admin, photo(t, 300, 300, color.RGBA{99, 9, 9, 255}))
	attach := func(m string, version int) {
		if code, body := act1(t, app, admin, "catalog.upsert_menu", map[string]any{"menu_id": "M1", "category_id": "C1", "work_group_id": "WG1", "name": "Es Kopi Susu", "price_rp": 22000, "active": true, "media_id": m, "version": version}); code != 200 {
			t.Fatalf("attach %d %s", code, body)
		}
	}
	attach(first, 1)
	attach(second, 2)
	for _, id := range []string{first, second} { // both files exist until retention passes
		if code, _ := do(t, app, "GET", "/media/"+id+"/card.jpg", "", ""); code != 200 {
			t.Fatalf("%s = %d", id, code)
		}
	}
	if n, _ := collector.Collect(context.Background(), time.Now()); n != 0 {
		t.Fatalf("collected %d inside retention", n)
	}
	if n, err := collector.Collect(context.Background(), time.Now().Add(8*24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("after retention collected %d, %v", n, err)
	}
	if code, _ := do(t, app, "GET", "/media/"+first+"/card.jpg", "", ""); code != 404 {
		t.Fatalf("orphan still served: %d", code)
	}
	if code, _ := do(t, app, "GET", "/media/"+second+"/card.jpg", "", ""); code != 200 {
		t.Fatalf("the photo in use was deleted: %d", code)
	}
	if got := catalogItems(t, app)[0]["image_url"]; got != "/media/"+second+"/card.jpg" {
		t.Fatalf("catalog = %v", got)
	}
	if n, _ := collector.Collect(context.Background(), time.Now().Add(365*24*time.Hour)); n != 0 {
		t.Fatalf("collected an attached photo: %d", n)
	}
}

func TestConcurrentUploadsOfOnePhotoStoreItOnce(t *testing.T) {
	app, admin, _ := qaApp(t)
	data := photo(t, 500, 500, color.RGBA{77, 77, 7, 255})
	ids := make([]string, 12)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, body := uploadMedia(t, app, admin, "file", data)
			if code != 201 {
				t.Errorf("upload %d = %d %s", i, code, body)
				return
			}
			ids[i] = mediaID(t, code, body)
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] {
			t.Fatalf("ids differ: %v", ids)
		}
	}
	if code, _ := do(t, app, "GET", "/media/"+ids[0]+"/card.jpg", "", ""); code != 200 {
		t.Fatalf("served = %d", code)
	}
	if n := count(t, `select count(*) from media_objects`); n != 1 {
		t.Fatalf("media rows = %d", n)
	}
}

// --- gateway/media store (was internal/ops/media_test.go) ---

var mediaSides = map[string]int{model.MediaThumb: 160, model.MediaCard: 640}

func pngOf(t *testing.T, w, h int, c color.Color) []byte { return photo(t, w, h, c) }

func TestPrepareAcceptsJPEGPNGWebPAndSizesVariants(t *testing.T) {
	s := media.New(t.TempDir())
	var jp bytes.Buffer
	jpeg.Encode(&jp, image.NewRGBA(image.Rect(0, 0, 1200, 800)), nil)
	webp, _ := base64.StdEncoding.DecodeString(tinyWebP)
	for name, tc := range map[string]struct {
		data         []byte
		mime         string
		cardW, cardH int
	}{
		"png":  {pngOf(t, 1600, 900, color.RGBA{200, 30, 30, 255}), "image/png", 640, 360},
		"jpeg": {jp.Bytes(), "image/jpeg", 640, 426},
		"webp": {webp, "image/webp", 8, 6},
	} {
		p, err := s.Prepare(bytes.NewReader(tc.data))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p.Object.Mime != tc.mime || p.Object.Width != tc.cardW || p.Object.Height != tc.cardH {
			t.Fatalf("%s: %+v", name, p.Object)
		}
		for variant, side := range mediaSides {
			cfg, format, err := image.DecodeConfig(bytes.NewReader(p.Variants[variant]))
			if err != nil || format != "jpeg" || max(cfg.Width, cfg.Height) > side {
				t.Fatalf("%s %s: %v %s %+v", name, variant, err, format, cfg)
			}
		}
		if len(p.Variants[model.MediaCard]) > 100<<10 {
			t.Fatalf("%s: card variant %d bytes exceeds the 100 KiB budget", name, len(p.Variants[model.MediaCard]))
		}
	}
}

func TestPrepareRejectsHostileInput(t *testing.T) {
	s := media.New(t.TempDir())
	big := bytes.Repeat([]byte("x"), model.MaxMediaBytes+1)
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"over 2 MiB":     {big, model.ErrMediaTooLarge},
		"pixel bomb":     {pngClaiming(20000, 20000), model.ErrMediaTooLarge},
		"side over 4096": {pngClaiming(5000, 10), model.ErrMediaTooLarge},
		"html as image":  {[]byte("<html><script>alert(1)</script></html>"), model.ErrMediaUnsupported},
		"svg":            {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), model.ErrMediaUnsupported},
		"gif":            {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), model.ErrMediaUnsupported},
		"empty":          {nil, model.ErrMediaUnsupported},
		"truncated png":  {pngOf(t, 50, 50, color.White)[:60], model.ErrMediaUnsupported},
	} {
		if _, err := s.Prepare(bytes.NewReader(tc.data)); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
}

func TestPrepareStripsMetadataAndTrailingPayload(t *testing.T) {
	var jp bytes.Buffer
	jpeg.Encode(&jp, image.NewRGBA(image.Rect(0, 0, 64, 64)), nil)
	raw := jp.Bytes()
	exif := append([]byte("Exif\x00\x00"), []byte("GPS-LAT-SECRET-6.2088S")...)
	seg := append([]byte{0xFF, 0xE1, byte((len(exif) + 2) >> 8), byte(len(exif) + 2)}, exif...)
	withMeta := append(append(append([]byte{}, raw[:2]...), seg...), raw[2:]...)
	withMeta = append(withMeta, []byte("<?php system($_GET['c']); ?>")...)
	if !bytes.Contains(withMeta, []byte("GPS-LAT-SECRET")) {
		t.Fatal("fixture lost its metadata")
	}
	p, err := media.New(t.TempDir()).Prepare(bytes.NewReader(withMeta))
	if err != nil {
		t.Fatal(err)
	}
	for variant, data := range p.Variants {
		if bytes.Contains(data, []byte("GPS-LAT-SECRET")) || bytes.Contains(data, []byte("system(")) {
			t.Fatalf("%s variant kept the uploaded metadata or trailing bytes", variant)
		}
	}
}

func TestTransparentPNGIsFlattenedOnWhite(t *testing.T) {
	p, err := media.New(t.TempDir()).Prepare(bytes.NewReader(pngOf(t, 40, 40, color.NRGBA{0, 0, 0, 0})))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(p.Variants[model.MediaCard]))
	r, g, b, _ := img.At(20, 20).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("transparent area became dark: %d %d %d", r>>8, g>>8, b>>8)
	}
}

func TestSamePhotoGetsSameIDAndDifferentPhotoDoesNot(t *testing.T) {
	s := media.New(t.TempDir())
	a1, _ := s.Prepare(bytes.NewReader(pngOf(t, 100, 100, color.RGBA{255, 0, 0, 255})))
	a2, _ := s.Prepare(bytes.NewReader(pngOf(t, 100, 100, color.RGBA{255, 0, 0, 255})))
	b, _ := s.Prepare(bytes.NewReader(pngOf(t, 100, 100, color.RGBA{0, 0, 255, 255})))
	if a1.Object.ID != a2.Object.ID || a1.Object.ID == b.Object.ID || len(a1.Object.ID) != 64 {
		t.Fatalf("ids %s %s %s", a1.Object.ID, a2.Object.ID, b.Object.ID)
	}
}

func TestWriteIsAtomicAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	s := media.New(dir)
	p, _ := s.Prepare(bytes.NewReader(pngOf(t, 300, 300, color.RGBA{9, 9, 9, 255})))
	for i := 0; i < 2; i++ { // rewriting the same photo is a no-op, not an error
		if err := s.Write(p); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	filepath.WalkDir(dir, func(path string, d os.DirEntry, _ error) error {
		if !d.IsDir() {
			names = append(names, d.Name())
		}
		return nil
	})
	if len(names) != 2 || strings.HasPrefix(names[0], ".") || strings.HasPrefix(names[1], ".") {
		t.Fatalf("files = %v", names)
	}
	f, err := s.Open(p.Object.ID, model.MediaCard)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestOpenAndRemoveCannotEscapeTheMediaDirectory(t *testing.T) {
	root := t.TempDir()
	secret := filepath.Join(root, "secret.jpg")
	os.WriteFile(secret, []byte("secret"), 0o600)
	s := media.New(filepath.Join(root, "media"))
	for _, id := range []string{"../secret", "..", "", strings.Repeat("g", 64), strings.Repeat("A", 64), strings.Repeat("a", 63), strings.Repeat("a", 64) + "/../.."} {
		if _, err := s.Open(id, "card"); !errors.Is(err, model.ErrMediaNotFound) {
			t.Errorf("Open(%q) = %v", id, err)
		}
		if err := s.Remove(id); err == nil {
			t.Errorf("Remove(%q) accepted", id)
		}
	}
	if _, err := s.Open(strings.Repeat("a", 64), "../../secret"); !errors.Is(err, model.ErrMediaNotFound) {
		t.Error("variant traversal accepted")
	}
	if _, err := os.Stat(secret); err != nil {
		t.Fatal("a file outside the media directory was touched")
	}
}

func TestWritableFailsWhenDirectoryIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	if err := media.New(dir).Writable(); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	if err := media.New(dir).Writable(); err == nil {
		t.Fatal("read-only media directory reported writable")
	}
}
