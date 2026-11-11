package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func (a *API) mountBranding(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/staff/tables", a.listTables)
	mux.HandleFunc("GET /api/v1/staff/settings/qris", a.getQRIS)
	mux.HandleFunc("POST /api/v1/staff/settings/qris", a.postQRIS)
	mux.HandleFunc("GET /api/v1/staff/settings/receipt-template", a.getReceiptTemplate)
	mux.HandleFunc("PUT /api/v1/staff/settings/receipt-template", a.putReceiptTemplate)
}

type baseKey struct{}

// publicBase is the origin guests open. PUBLIC_BASE_URL wins (a QR is printed and must not
// depend on the Host header of whoever asked); without it the request origin is used.
func (a *API) publicBase(r *http.Request) string {
	if base := strings.TrimRight(os.Getenv("PUBLIC_BASE_URL"), "/"); base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

type tableView struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Active  bool    `json:"active"`
	QRURL   *string `json:"qr_url"`
	Version int64   `json:"version"`
}

// A legacy table (created before 0011) has only the token hash, so there is nothing to print
// until an admin regenerates it: qr_url is null for it.
func newTableView(base string, t domain.Table) tableView {
	v := tableView{ID: t.ID, Name: t.Name, Active: t.Active, Version: t.Version}
	if t.Code != "" {
		u := base + "/#/t/" + t.Code
		v.QRURL = &u
	}
	return v
}

func tableResult(ctx context.Context, t domain.Table, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	base, _ := ctx.Value(baseKey{}).(string)
	b, err := marshalResult(newTableView(base, t), nil)
	return b, err
}

// listTables: O(T log T) over cafe_tables (tens of rows), unique name index order, one query.
func (a *API) listTables(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	tables, err := a.services.Catalog.Tables(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Daftar meja tidak dapat dibaca.")
		return
	}
	base := a.publicBase(r)
	out := make([]tableView, len(tables))
	for i, t := range tables {
		out[i] = newTableView(base, t)
	}
	respond(w, r, 200, map[string]any{"tables": out})
}

type qrisView struct {
	Configured   bool       `json:"configured"`
	Source       string     `json:"source"` // db | env | none
	MerchantName string     `json:"merchant_name"`
	ImageURL     *string    `json:"image_url"`
	MediaID      *string    `json:"media_id"`
	Revision     int64      `json:"revision"`
	UpdatedBy    *string    `json:"updated_by"`
	UpdatedAt    *time.Time `json:"updated_at"`
}

func (a *API) qrisView(ctx context.Context) (qrisView, error) {
	s, err := a.services.Branding.QRIS(ctx)
	if err != nil {
		return qrisView{}, err
	}
	img := qrisImagePath
	switch {
	case s != nil:
		return qrisView{Configured: true, Source: "db", MerchantName: s.MerchantName, ImageURL: &img, MediaID: &s.MediaID, Revision: s.Revision, UpdatedBy: &s.UpdatedBy, UpdatedAt: &s.UpdatedAt}, nil
	case a.qris != nil:
		return qrisView{Configured: true, Source: "env", MerchantName: a.qris.merchant, ImageURL: &img}, nil
	}
	return qrisView{Source: "none"}, nil
}

func (a *API) getQRIS(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	v, err := a.qrisView(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Pengaturan QRIS tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, v)
}

// postQRIS takes multipart: "file" (image) and optional "merchant_name" (defaults to the current name).
func (a *API) postQRIS(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat mengganti gambar QRIS.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, application.MaxMediaBytes+64<<10)
	reader, err := r.MultipartReader()
	if err != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Kirim gambar sebagai multipart.")
		return
	}
	var merchant string
	var object *domain.MediaObject
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if isBodyTooLarge(err) {
				problem(w, 413, "MEDIA_TOO_LARGE", "Gambar terlalu besar", "Maksimal 2 MiB dan 4096 piksel.")
			} else {
				problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Multipart rusak.")
			}
			return
		}
		switch part.FormName() {
		case "merchant_name":
			b, _ := io.ReadAll(io.LimitReader(part, 1024))
			merchant = string(b)
		case "file":
			if object != nil {
				problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Hanya satu berkas.")
				return
			}
			o, err := a.services.Media.Upload(r.Context(), part)
			switch {
			case err == nil:
				object = &o
			case errors.Is(err, application.ErrMediaTooLarge), isBodyTooLarge(err):
				problem(w, 413, "MEDIA_TOO_LARGE", "Gambar terlalu besar", "Maksimal 2 MiB dan 4096 piksel.")
				return
			case errors.Is(err, application.ErrMediaUnsupported):
				problem(w, 415, "MEDIA_UNSUPPORTED", "Format tidak didukung", "Gunakan JPEG, PNG, atau WebP yang valid.")
				return
			default:
				problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Gambar tidak dapat disimpan.")
				return
			}
		}
	}
	if object == nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Bagian \"file\" tidak ditemukan.")
		return
	}
	if strings.TrimSpace(merchant) == "" {
		cur, err := a.qrisView(r.Context())
		if err != nil {
			problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Pengaturan QRIS tidak dapat dibaca.")
			return
		}
		merchant = cur.MerchantName
	}
	if _, err := a.services.Branding.SetQRIS(r.Context(), object.ID, merchant, u.ID, string(u.Role)); err != nil {
		if errors.Is(err, application.ErrInvalidBranding) {
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Nama merchant wajib, maksimal 60 karakter.")
		} else {
			a.logger.Error("set qris failed", "error", err)
			problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "QRIS tidak dapat disimpan.")
		}
		return
	}
	v, err := a.qrisView(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Pengaturan QRIS tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, v)
}

// activeQRIS is the one place that decides where payment instructions come from: the admin's
// saved image first, the env file only while nothing is saved.
func (a *API) activeQRIS(ctx context.Context) (merchant, mediaID string, ok bool) {
	s, err := a.services.Branding.QRIS(ctx)
	switch {
	case err != nil:
		a.logger.Error("read qris failed", "error", err)
		return "", "", false
	case s != nil:
		return s.MerchantName, s.MediaID, true
	case a.qris != nil:
		return a.qris.merchant, "", true
	}
	return "", "", false
}

func (a *API) getReceiptTemplate(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	t, at, by, err := a.services.Branding.ReceiptTemplate(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Template struk tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, receiptView(t, at, by))
}

type receiptTemplateView struct {
	application.ReceiptTemplate
	UpdatedBy *string    `json:"updated_by"`
	UpdatedAt *time.Time `json:"updated_at"`
}

func receiptView(t application.ReceiptTemplate, at time.Time, by string) receiptTemplateView {
	v := receiptTemplateView{ReceiptTemplate: t}
	if t.Revision > 0 {
		v.UpdatedBy, v.UpdatedAt = &by, &at
	}
	return v
}

func (a *API) putReceiptTemplate(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat mengubah template struk.")
		return
	}
	var p struct {
		ExpectedRevision *int64 `json:"expected_revision"`
		ShowLogo         *bool  `json:"show_logo"`
		LogoMediaID      string `json:"logo_media_id"`
		CafeName         string `json:"cafe_name"`
		Address          string `json:"address"`
		Footer           string `json:"footer"`
		ShowTableOrName  *bool  `json:"show_table_or_name"`
		ShowQueue        *bool  `json:"show_queue"`
		ShowCashier      *bool  `json:"show_cashier"`
		PaperMM          int    `json:"paper_mm"`
	}
	if decode(r, &p) != nil || p.ExpectedRevision == nil || p.ShowLogo == nil || p.ShowTableOrName == nil || p.ShowQueue == nil || p.ShowCashier == nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Semua field template dan expected_revision wajib.")
		return
	}
	t, err := a.services.Branding.SetReceiptTemplate(r.Context(), application.ReceiptTemplate{
		ShowLogo: *p.ShowLogo, LogoMediaID: p.LogoMediaID, CafeName: p.CafeName, Address: p.Address, Footer: p.Footer,
		ShowTableOrName: *p.ShowTableOrName, ShowQueue: *p.ShowQueue, ShowCashier: *p.ShowCashier, PaperMM: p.PaperMM,
	}, *p.ExpectedRevision, u.ID, string(u.Role))
	switch {
	case err == nil:
		_, at, by, rerr := a.services.Branding.ReceiptTemplate(r.Context())
		if rerr != nil {
			problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Template tersimpan tetapi tidak dapat dibaca.")
			return
		}
		respond(w, r, 200, receiptView(t, at, by))
	case errors.Is(err, application.ErrBrandingConflict):
		problem(w, 409, "REVISION_CONFLICT", "Template berubah", "Muat template terbaru lalu ulangi.")
	case errors.Is(err, application.ErrInvalidBranding):
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Nama 1-40 karakter, alamat maksimal 4 baris x 40, footer maksimal 200, kertas 58 atau 80, logo maksimal 200 KiB.")
	default:
		a.logger.Error("set receipt template failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Template tidak dapat disimpan.")
	}
}
