package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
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
	orderID := r.PathValue("id")
	if _, err := a.cust.customers.Order(r.Context(), orderID); err != nil {
		if byCode, codeErr := a.cust.customers.OrderByCode(r.Context(), orderID); codeErr == nil {
			orderID = byCode.ID
		}
	}
	o, refunds, err := a.cust.customers.VerifyQRIS(r.Context(), u.ID, orderID, p.ProviderReference, p.AmountRp, p.ReceivedAt, time.Now().UTC())
	switch err.(type) {
	case nil:
		respond(w, r, 200, map[string]any{"order": o, "refunds": refunds})
	case *store.VerificationError:
		problem(w, 409, "QRIS_VERIFICATION_FAILED", "Verifikasi gagal", "Verifikasi tidak dapat dilakukan untuk pesanan ini.")
	default:
		if errors.Is(err, store.ErrNotFound) {
			problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia.")
		} else {
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Verifikasi tidak dapat diproses.")
		}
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
	var orders []*domain.Order
	if status == "" {
		orders = a.cust.customers.OrdersByStatus(r.Context(), domain.OrderAwaitingVerification)
	} else {
		orders = a.cust.customers.OrdersByStatus(r.Context(), status)
	}
	if orders == nil {
		orders = []*domain.Order{}
	}
	respond(w, r, 200, map[string]any{"items": orders})
}

func (a *API) staffOrderByCode(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	o, err := a.cust.customers.OrderByCode(r.Context(), r.PathValue("code"))
	if err != nil {
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Kode pesanan tidak dikenal.")
		return
	}
	respond(w, r, 200, o)
}
