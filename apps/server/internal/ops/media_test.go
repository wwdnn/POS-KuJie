package ops

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thekujie/server/internal/application"
)

// Smallest WebP cwebp produced for an 8x6 red image.
const tinyWebP = "UklGRjgAAABXRUJQVlA4ICwAAACQAQCdASoIAAYAAgA0JaACdLoAA5gA/vBsr/c1FbFvQ/9pZ/9Sz/6ln+KgAA=="

func pngOf(t *testing.T, w, h int, c color.Color) []byte {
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

func TestPrepareAcceptsJPEGPNGWebPAndSizesVariants(t *testing.T) {
	s := NewMediaStore(t.TempDir())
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
		for variant, side := range mediaVariants {
			cfg, format, err := image.DecodeConfig(bytes.NewReader(p.Variants[variant]))
			if err != nil || format != "jpeg" || max(cfg.Width, cfg.Height) > side {
				t.Fatalf("%s %s: %v %s %+v", name, variant, err, format, cfg)
			}
		}
		if len(p.Variants[application.MediaCard]) > 100<<10 {
			t.Fatalf("%s: card variant %d bytes exceeds the 100 KiB budget", name, len(p.Variants[application.MediaCard]))
		}
	}
}

func TestPrepareRejectsHostileInput(t *testing.T) {
	s := NewMediaStore(t.TempDir())
	big := bytes.Repeat([]byte("x"), application.MaxMediaBytes+1)
	for name, tc := range map[string]struct {
		data []byte
		want error
	}{
		"over 2 MiB":     {big, application.ErrMediaTooLarge},
		"pixel bomb":     {pngClaiming(20000, 20000), application.ErrMediaTooLarge},
		"side over 4096": {pngClaiming(5000, 10), application.ErrMediaTooLarge},
		"html as image":  {[]byte("<html><script>alert(1)</script></html>"), application.ErrMediaUnsupported},
		"svg":            {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), application.ErrMediaUnsupported},
		"gif":            {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), application.ErrMediaUnsupported},
		"empty":          {nil, application.ErrMediaUnsupported},
		"truncated png":  {pngOf(t, 50, 50, color.White)[:60], application.ErrMediaUnsupported},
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
	p, err := NewMediaStore(t.TempDir()).Prepare(bytes.NewReader(withMeta))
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
	p, err := NewMediaStore(t.TempDir()).Prepare(bytes.NewReader(pngOf(t, 40, 40, color.NRGBA{0, 0, 0, 0})))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := jpeg.Decode(bytes.NewReader(p.Variants[application.MediaCard]))
	r, g, b, _ := img.At(20, 20).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Fatalf("transparent area became dark: %d %d %d", r>>8, g>>8, b>>8)
	}
}

func TestSamePhotoGetsSameIDAndDifferentPhotoDoesNot(t *testing.T) {
	s := NewMediaStore(t.TempDir())
	a1, _ := s.Prepare(bytes.NewReader(pngOf(t, 100, 100, color.RGBA{255, 0, 0, 255})))
	a2, _ := s.Prepare(bytes.NewReader(pngOf(t, 100, 100, color.RGBA{255, 0, 0, 255})))
	b, _ := s.Prepare(bytes.NewReader(pngOf(t, 100, 100, color.RGBA{0, 0, 255, 255})))
	if a1.Object.ID != a2.Object.ID || a1.Object.ID == b.Object.ID || len(a1.Object.ID) != 64 {
		t.Fatalf("ids %s %s %s", a1.Object.ID, a2.Object.ID, b.Object.ID)
	}
}

func TestWriteIsAtomicAndLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	s := NewMediaStore(dir)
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
	f, err := s.Open(p.Object.ID, application.MediaCard)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestOpenAndRemoveCannotEscapeTheMediaDirectory(t *testing.T) {
	root := t.TempDir()
	secret := filepath.Join(root, "secret.jpg")
	os.WriteFile(secret, []byte("secret"), 0o600)
	s := NewMediaStore(filepath.Join(root, "media"))
	for _, id := range []string{"../secret", "..", "", strings.Repeat("g", 64), strings.Repeat("A", 64), strings.Repeat("a", 63), strings.Repeat("a", 64) + "/../.."} {
		if _, err := s.Open(id, "card"); !errors.Is(err, application.ErrMediaNotFound) {
			t.Errorf("Open(%q) = %v", id, err)
		}
		if err := s.Remove(id); err == nil {
			t.Errorf("Remove(%q) accepted", id)
		}
	}
	if _, err := s.Open(strings.Repeat("a", 64), "../../secret"); !errors.Is(err, application.ErrMediaNotFound) {
		t.Error("variant traversal accepted")
	}
	if _, err := os.Stat(secret); err != nil {
		t.Fatal("a file outside the media directory was touched")
	}
}

func TestWritableFailsWhenDirectoryIsReadOnly(t *testing.T) {
	dir := t.TempDir()
	if err := NewMediaStore(dir).Writable(); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	if err := NewMediaStore(dir).Writable(); err == nil {
		t.Fatal("read-only media directory reported writable")
	}
}
