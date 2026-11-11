package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func (a *API) mountP4Staff(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/mark-not-found", a.markNotFound)
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/cancel-not-found", a.cancelNotFound)
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/late-payment", a.latePayment)
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/link-double-payment", a.linkDoublePayment)
	mux.HandleFunc("POST /api/v1/staff/refunds/{refund_id}/complete", a.completeRefund)
	mux.HandleFunc("POST /api/v1/staff/refunds/{refund_id}/allocate", a.allocateRefund)
	mux.HandleFunc("GET /api/v1/staff/orders/{id}/refunds", a.orderRefunds)
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/corrections", a.addCorrection)
	mux.HandleFunc("GET /api/v1/staff/orders/{id}/corrections", a.listCorrections)
}

func (a *API) markNotFound(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	order, err := a.services.Correction.MarkPaymentNotFound(r.Context(), r.PathValue("id"), time.Now().UTC())
	if err != nil {
		a.p4Problem(w, err, "Pesanan tidak dapat ditandai")
		return
	}
	respond(w, r, 200, order)
}

func (a *API) cancelNotFound(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	var p struct {
		Reason string `json:"reason"`
	}
	if decode(r, &p) != nil || p.Reason == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Alasan pembatalan wajib diisi.")
		return
	}
	order, err := a.services.Correction.Cancel(r.Context(), r.PathValue("id"), p.Reason, time.Now().UTC())
	if err != nil {
		a.p4Problem(w, err, "Pesanan tidak dapat dibatalkan")
		return
	}
	respond(w, r, 200, order)
}

func (a *API) latePayment(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		ProviderReference string    `json:"provider_reference"`
		AmountRp          int64     `json:"amount_rp"`
		ReceivedAt        time.Time `json:"received_at"`
	}
	if decode(r, &p) != nil || p.ProviderReference == "" || p.AmountRp <= 0 {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Referensi dan nominal wajib diisi.")
		return
	}
	now := time.Now().UTC()
	if p.ReceivedAt.IsZero() {
		p.ReceivedAt = now
	}
	result, err := a.services.Payment.HandleLatePayment(r.Context(), application.LatePaymentCommand{
		PaymentID: randomToken(), RefundID: randomToken(), OrderID: r.PathValue("id"), ActorID: u.ID,
		ProviderReference: p.ProviderReference, AmountRp: p.AmountRp, ReceivedAt: p.ReceivedAt, At: now,
	})
	if err != nil {
		a.p4Problem(w, err, "Pembayaran terlambat tidak dapat diproses")
		return
	}
	respond(w, r, 200, map[string]any{"order": result.Order, "refunds": result.Refunds})
}

func (a *API) linkDoublePayment(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		ProviderReference string `json:"provider_reference"`
		AmountRp          int64  `json:"amount_rp"`
	}
	if decode(r, &p) != nil || p.ProviderReference == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Referensi wajib diisi.")
		return
	}
	result, err := a.services.Payment.LinkDoublePayment(r.Context(), application.DoublePaymentCommand{
		PaymentID: randomToken(), RefundID: randomToken(), OrderID: r.PathValue("id"), ActorID: u.ID,
		ProviderReference: p.ProviderReference, AmountRp: p.AmountRp, At: time.Now().UTC(),
	})
	if err != nil {
		a.p4Problem(w, err, "Pembayaran ganda tidak dapat dikaitkan")
		return
	}
	respond(w, r, 200, map[string]any{"order": result.Order, "refunds": result.Refunds})
}

func (a *API) completeRefund(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		Method        string `json:"method"`
		Ref           string `json:"ref"`
		CashAccountID string `json:"cash_account_id"`
	}
	if decode(r, &p) != nil || p.Method == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Metode pengembalian wajib diisi.")
		return
	}
	session, err := a.services.OperationalSession.Current(r.Context())
	if err != nil || session == nil {
		problem(w, 409, "NO_OPEN_SESSION", "Belum ada shift", "Buka shift sebelum menyelesaikan pengembalian.")
		return
	}
	refund, err := a.services.Refund.Complete(r.Context(), application.CompleteRefundCommand{
		DisbursementID: randomToken(), MovementID: randomToken(), RefundID: r.PathValue("refund_id"),
		Method: p.Method, CashAccountID: p.CashAccountID, SessionID: session.ID, Reference: p.Ref,
		ActorID: u.ID, ActorRole: string(u.Role), At: time.Now().UTC(),
	})
	if err != nil {
		a.p4Problem(w, err, "Refund tidak dapat diselesaikan")
		return
	}
	respond(w, r, 200, refund)
}

func (a *API) orderRefunds(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	refunds, err := a.services.Query.RefundsForOrder(r.Context(), r.PathValue("id"))
	if err != nil {
		a.p4Problem(w, err, "Refund tidak dapat dibaca")
		return
	}
	respond(w, r, 200, map[string]any{"items": refunds})
}

func (a *API) addCorrection(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat membuat koreksi.")
		return
	}
	var p struct {
		Reason    string `json:"reason"`
		Kind      string `json:"kind"`
		AmountRp  int64  `json:"amount_rp"`
		ItemLines string `json:"item_lines"`
	}
	if decode(r, &p) != nil || p.Reason == "" || p.Kind == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Alasan dan jenis koreksi wajib diisi.")
		return
	}
	correction, err := a.services.Correction.Add(r.Context(), application.CorrectionCommand{
		CorrectionID: randomToken(), RefundID: randomToken(), OrderID: r.PathValue("id"), ActorID: u.ID,
		Kind: p.Kind, Reason: p.Reason, AmountRp: p.AmountRp, ItemLines: p.ItemLines, At: time.Now().UTC(),
	})
	if err != nil {
		a.p4Problem(w, err, "Koreksi tidak dapat dibuat")
		return
	}
	respond(w, r, 201, correction)
}

func (a *API) listCorrections(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	corrections, err := a.services.Correction.ForOrder(r.Context(), r.PathValue("id"))
	if err != nil {
		a.p4Problem(w, err, "Koreksi tidak dapat dibaca")
		return
	}
	respond(w, r, 200, map[string]any{"items": corrections})
}

// p4Problem keeps one translation point from use-case errors to HTTP: a state
// the staff can fix by reloading is a conflict, a missing row is a 404, and
// anything else is a bad request rather than a server fault.
func (a *API) p4Problem(w http.ResponseWriter, err error, title string) {
	switch {
	case errors.Is(err, application.ErrOrderNotFound):
		problem(w, 404, "NOT_FOUND", "Tidak ditemukan", "Data tidak tersedia.")
	case errors.Is(err, application.ErrRefundExceedsPayment):
		problem(w, 409, "REFUND_EXCEEDS_PAYMENT", title, "Total pengembalian melebihi pembayaran terverifikasi.")
	case errors.Is(err, application.ErrNotAwaitingVerification),
		errors.Is(err, application.ErrNotMarkedNotFound),
		errors.Is(err, application.ErrOrderNotPaid),
		errors.Is(err, application.ErrNotLatePayment),
		errors.Is(err, application.ErrPaymentReferenceUsed),
		errors.Is(err, application.ErrInvalidPayment),
		errors.Is(err, application.ErrCounterCheckoutExpired),
		errors.Is(err, application.ErrInvalidRefund):
		problem(w, 409, "STATE_CONFLICT", title, "Status saat ini tidak mengizinkan tindakan ini.")
	default:
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Permintaan tidak dapat diproses.")
	}
}

// allocateRefund spends a pending late/double-payment refund on a new counter order (FR35, FR68, FR69).
func (a *API) allocateRefund(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		OrderID string `json:"order_id"`
	}
	if decode(r, &p) != nil || p.OrderID == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Pesanan tujuan wajib diisi.")
		return
	}
	result, err := a.services.Payment.AllocateRefund(r.Context(), application.AllocateRefundCommand{
		RefundID: r.PathValue("refund_id"), OrderID: p.OrderID, PaymentID: randomToken(), RestRefundID: randomToken(),
		ActorID: u.ID, At: time.Now().UTC(),
	})
	if err != nil {
		a.p4Problem(w, err, "Pengembalian tidak dapat dialokasikan")
		return
	}
	respond(w, r, 200, result)
}
