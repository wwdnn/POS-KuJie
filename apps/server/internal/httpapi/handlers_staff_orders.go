package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func (a *API) mountVerify(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/verify-qris", a.verifyQRIS)
}

func (a *API) verifyQRIS(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		ProviderReference   string    `json:"provider_reference"`
		ReceivingAccountKey string    `json:"receiving_account_key"`
		AmountRp            int64     `json:"amount_rp"`
		ReceivedAt          time.Time `json:"received_at"`
	}
	if decode(r, &p) != nil || p.ProviderReference == "" || p.AmountRp <= 0 {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Referensi dan nominal wajib diisi.")
		return
	}
	now := time.Now().UTC()
	if p.ReceivedAt.IsZero() {
		p.ReceivedAt = now
	}
	// Cashiers read the code off the printed slip, so accept either the
	// internal id or that code rather than making them look one up.
	orderID := r.PathValue("id")
	if order, err := a.services.Query.Order(r.Context(), orderID, now); err != nil || order == nil {
		if byCode, codeErr := a.services.Query.OrderByCode(r.Context(), orderID); codeErr == nil && byCode != nil {
			orderID = byCode.ID
		}
	}
	result, err := a.services.Payment.VerifyQRIS(r.Context(), application.VerifyQRISCommand{
		PaymentID: randomToken(), RefundID: randomToken(), OrderID: orderID, ActorID: u.ID,
		ProviderReference: p.ProviderReference, ReceivingAccountKey: p.ReceivingAccountKey,
		AmountRp: p.AmountRp, ReceivedAt: p.ReceivedAt, VerifiedAt: now,
	})
	switch {
	case err == nil:
		respond(w, r, 200, map[string]any{"order": result.Order, "refunds": result.Refunds})
	case errors.Is(err, application.ErrOrderNotFound):
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia.")
	case errors.Is(err, application.ErrCounterCheckoutExpired):
		problem(w, 409, "CHECKOUT_EXPIRED", "Batas bayar lewat", "Pesanan kedaluwarsa. Catat uang masuk lewat pembayaran terlambat agar bisa dikembalikan.")
	case errors.Is(err, application.ErrPaymentReferenceUsed):
		problem(w, 409, "QRIS_VERIFICATION_FAILED", "Verifikasi gagal", "Referensi ini sudah dipakai pesanan lain.")
	default:
		problem(w, 409, "QRIS_VERIFICATION_FAILED", "Verifikasi gagal", "Verifikasi tidak dapat dilakukan untuk pesanan ini.")
	}
}

func (a *API) mountStaffOrders(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/staff/orders", a.staffOrders)
	mux.HandleFunc("GET /api/v1/staff/orders/{code}", a.staffOrderByCode)
}

func (a *API) staffOrders(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	status := domain.OrderStatus(r.URL.Query().Get("status"))
	if status == "" {
		status = domain.OrderAwaitingVerification
	}
	orders, err := a.services.Query.OrdersByStatus(r.Context(), status)
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Pesanan tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, map[string]any{"items": orders})
}

func (a *API) staffOrderByCode(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	order, err := a.services.Query.OrderByCode(r.Context(), r.PathValue("code"))
	if err != nil || order == nil {
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Kode pesanan tidak dikenal.")
		return
	}
	respond(w, r, 200, order)
}

// staffTransactions is the Riwayat list. Both roles read it: it shows what the
// cashier already handled, and acting on a refund stays behind its own endpoint.
func (a *API) staffTransactions(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	rows, next, err := a.services.Query.Transactions(r.Context(), application.TransactionFilter{
		Search: strings.TrimSpace(q.Get("q")), RefundPending: q.Get("refund") == "pending",
	}, after, limit)
	if err != nil {
		a.logger.Error("transactions failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Riwayat tidak dapat dibaca.")
		return
	}
	out := map[string]any{"items": rows, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = signCursor(*next)
	}
	respond(w, r, 200, out)
}
