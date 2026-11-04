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
	o, refunds, err := a.cust.customers.VerifyQRIS(r.Context(), u.ID, r.PathValue("id"), p.ProviderReference, p.AmountRp, p.ReceivedAt, time.Now().UTC())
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
