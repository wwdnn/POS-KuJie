package model

import (
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/thekujie/server/internal/entity"
)

// Business errors of the payment and counter-sale features. Usecases return them
// unchanged so the action envelope and the future offline sync (T106) can classify them.
var (
	ErrOrderNotFound          = errors.New("order not found")
	ErrNotAwaitingClaim       = errors.New("order is not awaiting payment")
	ErrCheckoutExpired        = errors.New("checkout window passed")
	ErrCounterCheckoutExpired = errors.New("counter checkout window passed")
	ErrPaymentReferenceUsed   = errors.New("payment reference already used")
	ErrInvalidOrder           = errors.New("invalid order")
	ErrOrderingClosed         = errors.New("ordering is closed")
	ErrRepriceRequired        = errors.New("reprice required")
	ErrMenuUnavailable        = errors.New("menu unavailable")
	ErrDrawerShort            = errors.New("cash tendered is below amount due")
	ErrDuplicateCashSale      = errors.New("cash sale already recorded")
	ErrCashOnTableOrder       = errors.New("table orders are qris only")
	ErrStaleCashPolicy        = errors.New("cash policy revision moved")
	ErrCapabilityOff          = errors.New("capability is switched off")
	ErrInvalidCustomerLabel   = errors.New("customer label must be 1 to 60 characters")
)

// VerifyQRISRequest is the cashier's confirmation that money arrived.
type VerifyQRISRequest struct {
	ProviderReference   string    `json:"provider_reference"`
	ReceivingAccountKey string    `json:"receiving_account_key"`
	AmountRp            int64     `json:"amount_rp"`
	ReceivedAt          time.Time `json:"received_at"`
}

type VerifyQRISResponse struct {
	Order   entity.OrderView    `json:"order"`
	Refunds []entity.RefundView `json:"refunds"`
}

// CustomerLabel trims and checks the FR122 identity of a counter order.
// nil is an offline order queued before the field existed: "" when allowMissing.
func CustomerLabel(raw *string, allowMissing bool) (string, error) {
	if raw == nil {
		if allowMissing {
			return "", nil
		}
		return "", ErrInvalidCustomerLabel
	}
	label := strings.TrimSpace(*raw) // also strips NBSP U+00A0
	if n := utf8.RuneCountInString(label); n == 0 || n > 60 || strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return "", ErrInvalidCustomerLabel
	}
	return label, nil
}

func ProblemVerifyInput() *Problem {
	return NewProblem(http.StatusBadRequest, "INVALID_INPUT", "Data tidak valid", "Referensi dan nominal wajib diisi.")
}

func ProblemVerifyFailed(detail string) *Problem {
	return NewProblem(http.StatusConflict, "QRIS_VERIFICATION_FAILED", "Verifikasi gagal", detail)
}

func ProblemCheckoutExpiredStaff() *Problem {
	return NewProblem(http.StatusConflict, "CHECKOUT_EXPIRED", "Batas bayar lewat", "Pesanan kedaluwarsa. Catat uang masuk lewat pembayaran terlambat agar bisa dikembalikan.")
}

func ProblemPaymentWindowExpired() *Problem {
	return NewProblem(http.StatusConflict, "PAYMENT_WINDOW_EXPIRED", "Batas waktu habis", "Buat pesanan baru.")
}

func ProblemClaimInvalid() *Problem {
	return NewProblem(http.StatusConflict, "CLAIM_INVALID", "Klaim tidak dapat diproses", "Status pesanan tidak mengizinkan klaim pembayaran.")
}

// ProblemFromPayment maps what a staff action may return; nil means "not mine".
// Unlisted errors (drawer short, duplicate sale...) stay 500, as the previous API answered.
func ProblemFromPayment(err error) *Problem {
	switch {
	case errors.Is(err, ErrInvalidOrder):
		return ProblemInvalidAction()
	case errors.Is(err, ErrOrderNotFound):
		return NewProblem(http.StatusNotFound, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia.")
	case errors.Is(err, ErrInvalidCustomerLabel):
		return NewProblem(http.StatusBadRequest, "INVALID_CUSTOMER_LABEL", "Identitas pesanan tidak valid", "Isi nomor meja atau nama pelanggan, 1 sampai 60 karakter.")
	case errors.Is(err, ErrCapabilityOff):
		return NewProblem(http.StatusServiceUnavailable, "CAPABILITY_OFF", "Fitur dimatikan", "Penjualan QRIS kasir sedang dimatikan.")
	case errors.Is(err, ErrOrderingClosed):
		return NewProblem(http.StatusConflict, "ORDERING_CLOSED", "Pemesanan ditutup", "Tidak ada shift yang menerima pesanan.")
	case errors.Is(err, ErrRepriceRequired):
		return NewProblem(http.StatusConflict, "REPRICE_REQUIRED", "Harga berubah", "Muat ulang katalog lalu hitung ulang.")
	case errors.Is(err, ErrMenuUnavailable):
		return NewProblem(http.StatusConflict, "MENU_UNAVAILABLE", "Menu tidak tersedia", "Ada menu yang habis atau nonaktif.")
	}
	return nil
}
