package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
)

type customerAPI struct {
	*API
	customers *store.CustomerStore
}

func (a *API) customer() *customerAPI {
	if a.cust == nil {
		a.cust = &customerAPI{API: a, customers: store.NewCustomerStore()}
	}
	return a.cust
}

func (a *API) mountCustomer(mux *http.ServeMux) {
	c := a.customer()
	mux.HandleFunc("POST /api/v1/customer/sessions", c.createSession)
	mux.HandleFunc("GET /api/v1/customer/catalog", c.catalog)
	mux.HandleFunc("GET /api/v1/customer/table-contexts/{token}", c.tableContext)
	mux.HandleFunc("GET /api/v1/customer/service-status", c.serviceStatus)
	mux.HandleFunc("POST /api/v1/customer/orders", c.createOrder)
	mux.HandleFunc("GET /api/v1/customer/orders", c.listOrders)
	mux.HandleFunc("GET /api/v1/customer/orders/{id}", c.getOrder)
	mux.HandleFunc("POST /api/v1/customer/orders/{id}/payment-claims", c.claimPaid)
}

func (c *customerAPI) createSession(w http.ResponseWriter, r *http.Request) {
	var p struct {
		TableID string `json:"table_id"`
	}
	if decode(r, &p) != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Isi permintaan tidak sah.")
		return
	}
	s, err := c.customers.CreateSession(r.Context(), p.TableID)
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Sesi tidak dapat dibuat.")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "customer_session", Value: s.ID, Path: "/api/v1/customer", HttpOnly: true, SameSite: http.SameSiteLaxMode})
	respond(w, r, 200, map[string]any{"session_id": s.ID})
}

func (c *customerAPI) session(w http.ResponseWriter, r *http.Request) (store.CustomerSession, bool) {
	cookie, err := r.Cookie("customer_session")
	if err != nil || cookie.Value == "" {
		problem(w, 401, "UNAUTHORIZED", "Akses ditolak", "Sesi pelanggan tidak tersedia.")
		return store.CustomerSession{}, false
	}
	s, err := c.customers.SessionByID(r.Context(), cookie.Value)
	if err != nil {
		problem(w, 401, "UNAUTHORIZED", "Akses ditolak", "Sesi pelanggan tidak valid.")
		return store.CustomerSession{}, false
	}
	return s, true
}

func (c *customerAPI) tableContext(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	t, err := c.store.TableByToken(r.Context(), token)
	if err != nil || !t.Active {
		problem(w, 404, "TABLE_NOT_FOUND", "Meja tidak ditemukan", "Kode QR tidak valid. Silakan hubungi staf.")
		return
	}
	respond(w, r, 200, map[string]any{"table": t, "confirm_required": true})
}

func (c *customerAPI) catalog(w http.ResponseWriter, r *http.Request) {
	cats, menus, groups := c.store.Catalog(r.Context())
	respond(w, r, 200, map[string]any{"categories": cats, "items": menus, "option_groups": groups})
}

func (c *customerAPI) serviceStatus(w http.ResponseWriter, r *http.Request) {
	s, err := c.store.CurrentSession(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Status tidak dapat dibaca.")
		return
	}
	open := s.Status == domain.ActiveAccepting
	respond(w, r, 200, map[string]any{"ordering_open": open, "status": s.Status})
}

func (c *customerAPI) createOrder(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	var req store.NewOrder
	if decode(r, &req) != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Format pesanan tidak sah.")
		return
	}
	if req.OrderID == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Identitas pesanan wajib ada.")
		return
	}
	sess, err := c.store.CurrentSession(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Sesi operasional tidak dapat dibaca.")
		return
	}
	snap := c.store.CatalogSnapshot(r.Context())
	o, err := c.customers.CreateOrder(r.Context(), s, sess, snap, req)
	switch err.(type) {
	case nil:
		respond(w, r, 201, o)
	case *store.OrderingClosedError:
		problem(w, 409, "ORDERING_CLOSED", "Pemesanan tutup", "Saat ini kafe tidak menerima pesanan baru.")
	case *store.RepriceError:
		problem(w, 409, "REPRICE_REQUIRED", "Total berubah", "Harga atau ketersediaan menu berubah. Tinjau ulang pesanan Anda.")
	case *store.ActiveUnpaidError:
		problem(w, 409, "ACTIVE_UNPAID_ORDER", "Masih ada pesanan belum lunas", "Selesaikan pesanan sebelumnya sebelum memesan lagi.")
	case *store.ExpiredError:
		problem(w, 409, "PAYMENT_WINDOW_EXPIRED", "Batas waktu habis", "Buat pesanan baru.")
	default:
		if errors.Is(err, store.ErrNotFound) {
			problem(w, 404, "NOT_FOUND", "Menu tidak tersedia", "Ada menu yang sudah habis atau tidak aktif.")
		} else {
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Pesanan tidak dapat diproses.")
		}
	}
}

func (c *customerAPI) listOrders(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	orders := c.customers.OrdersBySession(r.Context(), s.ID)
	if orders == nil {
		orders = []*domain.Order{}
	}
	respond(w, r, 200, map[string]any{"items": orders})
}

func (c *customerAPI) getOrder(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	o, err := c.customers.Order(r.Context(), r.PathValue("id"))
	if err != nil || o.CustomerSessionID != s.ID {
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia untuk sesi ini.")
		return
	}
	respond(w, r, 200, o)
}

func (c *customerAPI) claimPaid(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	o, err := c.customers.Order(r.Context(), r.PathValue("id"))
	if err != nil || o.CustomerSessionID != s.ID {
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia untuk sesi ini.")
		return
	}
	updated, err := c.customers.ClaimPaid(r.Context(), o.ID, time.Now().UTC())
	switch err.(type) {
	case nil:
		respond(w, r, 200, updated)
	case *store.ExpiredError:
		problem(w, 409, "PAYMENT_WINDOW_EXPIRED", "Batas waktu habis", "Buat pesanan baru.")
	case *store.ClaimError:
		problem(w, 409, "CLAIM_INVALID", "Klaim tidak dapat diproses", "Status pesanan tidak mengizinkan klaim pembayaran.")
	default:
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Klaim tidak dapat diproses.")
	}
}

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
