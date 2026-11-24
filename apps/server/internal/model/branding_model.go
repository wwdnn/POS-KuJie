package model

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// FR123 (QRIS image) and FR124 (receipt template): admin-managed single-row settings.
const (
	MaxReceiptLineRunes   = 40 // 80 mm paper
	MaxReceipt58LineRunes = 32 // 58 mm paper
	MaxReceiptAddressRows = 4
	MaxReceiptFooterRunes = 200
	MaxReceiptLogoBytes   = 200 << 10
	MaxMerchantNameRunes  = 60
	MaxTicketTitleRunes   = 40
	MaxTicketFooterRunes  = 100
)

type QRISSetting struct {
	MediaID      string    `json:"media_id"`
	MerchantName string    `json:"merchant_name"`
	Revision     int64     `json:"revision"`
	UpdatedBy    string    `json:"updated_by"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// EnvQRIS is the static QRIS read from QRIS_MERCHANT_NAME / QRIS_IMAGE_FILE at startup.
type EnvQRIS struct {
	Merchant string
	Image    []byte
	Mime     string
}

// QRISView is what the staff settings endpoints answer.
type QRISView struct {
	Configured   bool       `json:"configured"`
	Source       string     `json:"source"` // db | env | none
	MerchantName string     `json:"merchant_name"`
	ImageURL     *string    `json:"image_url"`
	MediaID      *string    `json:"media_id"`
	Revision     int64      `json:"revision"`
	UpdatedBy    *string    `json:"updated_by"`
	UpdatedAt    *time.Time `json:"updated_at"`
}

const QRISImagePath = "/api/v1/customer/qris-image"

// ReceiptTemplate is the printable layout. Revision 0 = built-in default (no row).
type ReceiptTemplate struct {
	ShowLogo        bool   `json:"show_logo"`
	LogoMediaID     string `json:"logo_media_id"`
	LogoURL         string `json:"logo_url"`
	CafeName        string `json:"cafe_name"`
	Address         string `json:"address"`
	Footer          string `json:"footer"`
	ShowTableOrName bool   `json:"show_table_or_name"`
	ShowQueue       bool   `json:"show_queue"`
	ShowCashier     bool   `json:"show_cashier"`
	PaperMM         int    `json:"paper_mm"`
	Revision        int64  `json:"revision"`
}

func DefaultReceiptTemplate() ReceiptTemplate {
	return ReceiptTemplate{CafeName: "The Kujie", Footer: "Terima kasih", ShowTableOrName: true, ShowQueue: true, ShowCashier: true, PaperMM: 80}
}

func (t *ReceiptTemplate) WithLogoURL() {
	t.LogoURL = ""
	if t.LogoMediaID != "" {
		t.LogoURL = MediaURL(t.LogoMediaID, MediaCard)
	}
}

// ReceiptConfigJSON is the validated payload stored in receipt_template.config (no logo, no revision).
func (t ReceiptTemplate) ReceiptConfigJSON() []byte {
	b, _ := json.Marshal(struct {
		ShowLogo        bool   `json:"show_logo"`
		CafeName        string `json:"cafe_name"`
		Address         string `json:"address"`
		Footer          string `json:"footer"`
		ShowTableOrName bool   `json:"show_table_or_name"`
		ShowQueue       bool   `json:"show_queue"`
		ShowCashier     bool   `json:"show_cashier"`
		PaperMM         int    `json:"paper_mm"`
	}{t.ShowLogo, t.CafeName, t.Address, t.Footer, t.ShowTableOrName, t.ShowQueue, t.ShowCashier, t.PaperMM})
	return b
}

type ReceiptTemplateView struct {
	ReceiptTemplate
	UpdatedBy *string    `json:"updated_by"`
	UpdatedAt *time.Time `json:"updated_at"`
}

type UpdateReceiptRequest struct {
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
	ActorID          string `json:"-"`
	ActorRole        string `json:"-"`
}

// TicketTemplate is the per work group kitchen/bar ticket layout. Revision 0 = group without a row.
type TicketTemplate struct {
	GroupID   string    `json:"group_id"`
	GroupName string    `json:"group_name,omitempty"`
	Title     string    `json:"title"`
	Footer    string    `json:"footer"`
	Revision  int64     `json:"revision"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

func ProblemInvalidReceipt() *Problem {
	return ProblemInvalidInput("Nama 1-40 karakter (58 mm: 32), alamat maksimal 4 baris x 40 (58 mm: 32), tanpa karakter format tak terlihat, footer maksimal 200, kertas 58 atau 80, logo maksimal 200 KiB.")
}

func ProblemInvalidMerchant() *Problem {
	return ProblemInvalidInput("Nama merchant wajib, maksimal 60 karakter.")
}

func ProblemReceiptConflict() *Problem {
	return NewProblem(http.StatusConflict, "REVISION_CONFLICT", "Template berubah", "Muat template terbaru lalu ulangi.")
}

func ProblemMediaNotFound() *Problem {
	return NewProblem(http.StatusConflict, "MEDIA_NOT_FOUND", "Gambar tidak ditemukan", "Gambar yang diunggah sudah dihapus. Unggah ulang.")
}

func ProblemQRISUnavailable() *Problem {
	return NewProblem(http.StatusNotFound, "NOT_FOUND", "QRIS belum tersedia", "Hubungi kasir untuk pembayaran.")
}

func ProblemInvalidSettings() *Problem { return ProblemInvalidInput("Periksa isi pengaturan.") }

var (
	ErrInvalidBranding  = errors.New("invalid branding setting")
	ErrBrandingConflict = errors.New("branding revision conflict")
	ErrInvalidSettings  = errors.New("invalid settings")
)
