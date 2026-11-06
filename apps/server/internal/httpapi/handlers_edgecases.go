package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
)

func (a *API) mountP4Staff(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/mark-not-found", a.markNotFound)
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/cancel-not-found", a.cancelNotFound)
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/late-payment", a.latePayment)
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/link-double-payment", a.linkDoublePayment)
	mux.HandleFunc("POST /api/v1/staff/refunds/{refund_id}/complete", a.completeRefund)
	mux.HandleFunc("GET /api/v1/staff/orders/{id}/refunds", a.orderRefunds)
	mux.HandleFunc("POST /api/v1/staff/orders/{id}/corrections", a.addCorrection)
	mux.HandleFunc("GET /api/v1/staff/orders/{id}/corrections", a.listCorrections)
}

func (a *API) markNotFound(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	o, err := a.cust.customers.MarkNotFound(r.Context(), r.PathValue("id"), time.Now().UTC())
	if err != nil {
		a.p4Problem(w, err, "Pesanan tidak dapat ditandai")
		return
	}
	respond(w, r, 200, o)
	_ = u
}

func (a *API) cancelNotFound(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Reason string `json:"reason"`
	}
	if decode(r, &p) != nil || p.Reason == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Alasan pembatalan wajib diisi.")
		return
	}
	o, err := a.cust.customers.CancelNotFound(r.Context(), r.PathValue("id"), p.Reason, time.Now().UTC())
	if err != nil {
		a.p4Problem(w, err, "Pesanan tidak dapat dibatalkan")
		return
	}
	respond(w, r, 200, o)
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
	if p.ReceivedAt.IsZero() {
		p.ReceivedAt = time.Now().UTC()
	}
	o, refunds, err := a.cust.customers.HandleLatePayment(r.Context(), u.ID, r.PathValue("id"), p.ProviderReference, p.AmountRp, p.ReceivedAt, time.Now().UTC())
	if err != nil {
		a.p4Problem(w, err, "Pembayaran terlambat tidak dapat diproses")
		return
	}
	respond(w, r, 200, map[string]any{"order": o, "refunds": refunds})
}

func (a *API) linkDoublePayment(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		ProviderReference string `json:"provider_reference"`
	}
	if decode(r, &p) != nil || p.ProviderReference == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Referensi wajib diisi.")
		return
	}
	o, refunds, err := a.cust.customers.LinkDoublePayment(r.Context(), u.ID, r.PathValue("id"), p.ProviderReference, time.Now().UTC())
	if err != nil {
		a.p4Problem(w, err, "Pembayaran ganda tidak dapat dikaitkan")
		return
	}
	respond(w, r, 200, map[string]any{"order": o, "refunds": refunds})
}

func (a *API) completeRefund(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		Method string `json:"method"`
		Ref    string `json:"ref"`
	}
	if decode(r, &p) != nil || p.Method == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Metode pengembalian wajib diisi.")
		return
	}
	refund, err := a.cust.customers.CompleteRefund(r.Context(), u.ID, r.PathValue("refund_id"), p.Method, p.Ref, time.Now().UTC())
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
	refunds := a.cust.customers.RefundsFor(r.Context(), r.PathValue("id"))
	if refunds == nil {
		refunds = []domain.Refund{}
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
	o, err := a.cust.customers.AddCorrection(r.Context(), u.ID, r.PathValue("id"), p.Reason, p.Kind, p.AmountRp, p.ItemLines, time.Now().UTC())
	if err != nil {
		a.p4Problem(w, err, "Koreksi tidak dapat dibuat")
		return
	}
	respond(w, r, 201, o)
}

func (a *API) listCorrections(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	o, err := a.cust.customers.Order(r.Context(), r.PathValue("id"))
	if err != nil {
		a.p4Problem(w, err, "Pesanan tidak ditemukan")
		return
	}
	cors := o.Corrections
	if cors == nil {
		cors = []domain.Correction{}
	}
	respond(w, r, 200, map[string]any{"items": cors})
}

func (a *API) p4Problem(w http.ResponseWriter, err error, title string) {
	switch e := err.(type) {
	case *store.OrderingClosedError, *store.ClaimError, *store.VerificationError:
		problem(w, 409, "STATE_CONFLICT", title, e.Error())
	default:
		if errors.Is(err, store.ErrNotFound) {
			problem(w, 404, "NOT_FOUND", "Tidak ditemukan", "Data tidak tersedia.")
		} else {
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Permintaan tidak dapat diproses.")
		}
	}
}
