package httpapi

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGzipCatalog(t *testing.T) {
	h := gzipCatalog(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(strings.Repeat("menu", 100))) }))
	r := httptest.NewRequest("GET", "/api/v1/customer/catalog", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	zr, err := gzip.NewReader(w.Body)
	if err != nil || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("tidak gzip: %v", err)
	}
	if b, _ := io.ReadAll(zr); len(b) != 400 {
		t.Fatalf("isi salah: %d", len(b))
	}
	for _, c := range []struct{ path, enc string }{{"/api/v1/customer/catalog", ""}, {"/api/v1/customer/events", "gzip"}} {
		r := httptest.NewRequest("GET", c.path, nil)
		r.Header.Set("Accept-Encoding", c.enc)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Header().Get("Content-Encoding") != "" {
			t.Fatalf("seharusnya tanpa gzip: %s %q", c.path, c.enc)
		}
	}
}
