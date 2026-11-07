package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func (a *API) mountMedia(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/admin/media", a.uploadMedia)
	mux.HandleFunc("GET /media/{id}/{file}", a.serveMedia)
}

// uploadMedia accepts one multipart part named "file". The body is capped
// before parsing so an oversized upload is cut off, not buffered.
func (a *API) uploadMedia(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat mengunggah foto.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, application.MaxMediaBytes+64<<10)
	reader, err := r.MultipartReader()
	if err != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Kirim foto sebagai multipart.")
		return
	}
	for {
		part, err := reader.NextPart()
		if err != nil {
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Bagian \"file\" tidak ditemukan.")
			return
		}
		if part.FormName() != "file" {
			continue
		}
		object, err := a.services.Media.Upload(r.Context(), part)
		switch {
		case err == nil:
			respond(w, r, 201, map[string]any{
				"media":     object,
				"image_url": application.MediaURL(object.ID, application.MediaCard),
				"thumb_url": application.MediaURL(object.ID, application.MediaThumb),
			})
		case errors.Is(err, application.ErrMediaTooLarge), isBodyTooLarge(err):
			problem(w, 413, "MEDIA_TOO_LARGE", "Foto terlalu besar", "Maksimal 2 MiB dan 4096 piksel.")
		case errors.Is(err, application.ErrMediaUnsupported):
			problem(w, 415, "MEDIA_UNSUPPORTED", "Format tidak didukung", "Gunakan JPEG, PNG, atau WebP yang valid.")
		default:
			problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Foto tidak dapat disimpan.")
		}
		return
	}
}

func isBodyTooLarge(err error) bool {
	var tooLarge *http.MaxBytesError
	return errors.As(err, &tooLarge)
}

// serveMedia is public: guests load menu photos without a session. The URL is
// content addressed, so it is cached as immutable.
func (a *API) serveMedia(w http.ResponseWriter, r *http.Request) {
	variant, found := strings.CutSuffix(r.PathValue("file"), ".jpg")
	if !found {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	f, err := a.services.Media.Open(id, variant)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("ETag", `"`+id+variant+`"`)
	http.ServeContent(w, r, "", time.Time{}, f)
}
