package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

type customerAPI struct {
	*API
}

func (a *API) customer() *customerAPI {
	if a.cust == nil {
		a.cust = &customerAPI{API: a}
	}
	return a.cust
}

func (a *API) mountCustomer(mux *http.ServeMux) {
	c := a.customer()
	mux.HandleFunc("POST /api/v1/customer/sessions", c.createSession)
	mux.HandleFunc("GET /api/v1/customer/csrf-token", c.csrfToken)
	mux.HandleFunc("GET /api/v1/customer/catalog", c.catalog)
	mux.HandleFunc("GET /api/v1/customer/table-contexts/{token}", c.tableContext)
	mux.HandleFunc("GET /api/v1/customer/service-status", c.serviceStatus)
	mux.HandleFunc("GET "+qrisImagePath, c.qrisImage)
	mux.HandleFunc("POST /api/v1/customer/orders", c.createOrder)
	mux.HandleFunc("GET /api/v1/customer/orders", c.listOrders)
	mux.HandleFunc("GET /api/v1/customer/orders/{id}", c.getOrder)
	mux.HandleFunc("POST /api/v1/customer/orders/{id}/payment-claims", c.claimPaid)
	mux.HandleFunc("GET /api/v1/customer/orders/{id}/receipt", c.receipt)
	mux.HandleFunc("GET /api/v1/customer/submissions/{id}", c.submission)
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (c *customerAPI) createSession(w http.ResponseWriter, r *http.Request) {
	var p struct {
		TableID string `json:"table_id"`
		Entry   string `json:"entry"` // "reserve" = general reserve link, no table (FR84)
	}
	if decode(r, &p) != nil || (p.Entry != "" && p.Entry != "reserve") || (p.Entry == "reserve") == (p.TableID != "") {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Isi permintaan tidak sah.")
		return
	}
	command := application.NewCustomerSession{
		SessionID: randomToken(), TableID: p.TableID, Reserve: p.Entry == "reserve",
		Token: randomToken(), At: time.Now().UTC(),
	}
	session, err := c.services.CustomerSession.Create(r.Context(), command)
	switch {
	case err == nil:
	case errors.Is(err, application.ErrTableNotFound):
		problem(w, 404, "TABLE_NOT_FOUND", "Meja tidak ditemukan", "Meja tidak tersedia.")
		return
	default:
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Sesi tidak dapat dibuat.")
		return
	}
	// The cookie carries the raw token; only its fingerprint is stored, so a
	// database copy cannot be turned back into a live session.
	http.SetCookie(w, &http.Cookie{
		Name: "customer_session", Value: session.Token, Path: "/api/v1/customer",
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode,
		MaxAge: int(application.CustomerSessionDuration / time.Second),
	})
	respond(w, r, 200, map[string]any{"session_id": session.ID, "csrf_token": session.CSRFToken})
}

// csrfToken lets a reloaded browser recover its token: the session cookie is
// HttpOnly, so the page cannot read it back from JavaScript.
func (c *customerAPI) csrfToken(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	respond(w, r, 200, map[string]any{"csrf_token": s.CSRFToken, "session_id": s.ID, "table_id": s.TableID})
}

// guard keeps a cookie-authenticated mutation from being driven by another
// site: the browser must prove it holds the session's CSRF token, and any
// request the browser itself labels cross-site is refused.
func (c *customerAPI) guard(w http.ResponseWriter, r *http.Request, s application.CustomerSession) bool {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return true
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "same-site", "none":
	default:
		problem(w, 403, "FORBIDDEN", "Permintaan ditolak", "Permintaan berasal dari situs lain.")
		return false
	}
	if token := r.Header.Get("X-CSRF-Token"); s.CSRFToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.CSRFToken)) != 1 {
		problem(w, 403, "FORBIDDEN", "Permintaan ditolak", "Token keamanan tidak valid.")
		return false
	}
	return true
}

func (c *customerAPI) session(w http.ResponseWriter, r *http.Request) (application.CustomerSession, bool) {
	cookie, err := r.Cookie("customer_session")
	if err != nil || cookie.Value == "" {
		problem(w, 401, "UNAUTHORIZED", "Akses ditolak", "Sesi pelanggan tidak tersedia.")
		return application.CustomerSession{}, false
	}
	s, err := c.services.CustomerSession.ByToken(r.Context(), cookie.Value, time.Now().UTC())
	if err != nil {
		problem(w, 401, "UNAUTHORIZED", "Akses ditolak", "Sesi pelanggan tidak valid.")
		return application.CustomerSession{}, false
	}
	if !c.guard(w, r, s) {
		return application.CustomerSession{}, false
	}
	return s, true
}

func (c *customerAPI) tableContext(w http.ResponseWriter, r *http.Request) {
	table, err := c.services.Catalog.TableByToken(r.Context(), r.PathValue("token"))
	if err != nil {
		problem(w, 404, "TABLE_NOT_FOUND", "Meja tidak ditemukan", "Kode QR tidak valid. Silakan hubungi staf.")
		return
	}
	respond(w, r, 200, map[string]any{"table": table, "confirm_required": true})
}

func (c *customerAPI) catalog(w http.ResponseWriter, r *http.Request) {
	result, err := c.services.Catalog.List(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Katalog tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, map[string]any{"categories": result.Categories, "items": result.Items, "option_groups": result.OptionGroups})
}

func (c *customerAPI) serviceStatus(w http.ResponseWriter, r *http.Request) {
	session, err := c.services.OperationalSession.Current(r.Context())
	if errors.Is(err, application.ErrNoOpenSession) {
		session, err = nil, nil // belum dibuka atau sudah ditutup: pelanggan tetap harus bisa membaca status tutup
	}
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Status tidak dapat dibaca.")
		return
	}
	settings, err := c.services.Settings.Current(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Status tidak dapat dibaca.")
		return
	}
	out := map[string]any{"ordering_open": false, "status": domain.Closed, "takeaway_fee_rp": settings.TakeawayFeeRp}
	if session != nil {
		out["ordering_open"] = session.Status == domain.ActiveAccepting
		out["status"] = session.Status
	}
	respond(w, r, 200, out)
}

type newOrderRequest struct {
	OrderID         string `json:"order_id"`
	ServiceType     string `json:"service_type"`
	AcceptedTotalRp int64  `json:"accepted_total_rp"`
	Items           []struct {
		ItemID    string   `json:"item_id"` // ignored: server assigns line ids
		MenuID    string   `json:"menu_id"`
		Quantity  int      `json:"quantity"`
		OptionIDs []string `json:"option_ids"`
		Notes     string   `json:"notes"`
	} `json:"items"`
}

// hash fingerprints what the guest asked for. Line ids are ignored (the server
// assigns them), so only the basket, service type, and accepted total count.
func (req newOrderRequest) hash() []byte {
	type line struct {
		MenuID    string   `json:"m"`
		Quantity  int      `json:"q"`
		OptionIDs []string `json:"o"`
		Notes     string   `json:"n"`
	}
	lines := make([]line, 0, len(req.Items))
	for _, item := range req.Items {
		options := append([]string{}, item.OptionIDs...)
		sort.Strings(options)
		lines = append(lines, line{item.MenuID, item.Quantity, options, item.Notes})
	}
	raw, _ := json.Marshal(struct {
		S string `json:"s"`
		T int64  `json:"t"`
		L []line `json:"l"`
	}{req.ServiceType, req.AcceptedTotalRp, lines})
	sum := sha256.Sum256(raw)
	return sum[:]
}

func (c *customerAPI) createOrder(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	var req newOrderRequest
	if decode(r, &req) != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Format pesanan tidak sah.")
		return
	}
	// The header is the submission identity. A body order_id is accepted for
	// older clients but must agree, so the two can never name different orders.
	key := r.Header.Get("Idempotency-Key")
	if key == "" || len(key) > 64 || (req.OrderID != "" && req.OrderID != key) {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Header Idempotency-Key wajib ada dan harus sama dengan order_id.")
		return
	}
	req.OrderID = key
	command := application.CreateOrderCommand{
		OrderID: req.OrderID, CustomerSessionID: s.ID,
		ServiceType:     domain.ServiceType(req.ServiceType),
		AcceptedTotalRp: req.AcceptedTotalRp, Now: time.Now().UTC(), RequestHash: req.hash(),
	}
	for index, item := range req.Items {
		command.Items = append(command.Items, application.CreateOrderItem{
			// The server owns line identity: a client that retries must not be
			// able to collide two different lines onto one id.
			ItemID: fmt.Sprintf("%s-%d", req.OrderID, index+1),
			MenuID: item.MenuID, Quantity: item.Quantity,
			OptionIDs: item.OptionIDs, Notes: item.Notes,
		})
	}
	order, err := c.services.Order.Create(r.Context(), command)
	switch {
	case err == nil:
		// Same body as GET so 201, replay and read never disagree.
		view, verr := c.services.Query.CustomerOrder(r.Context(), order.ID, s.ID, time.Now().UTC())
		if verr != nil {
			problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Pesanan tersimpan tetapi tidak dapat dibaca.")
			return
		}
		status := 201
		if order.Replayed {
			status = 200
		}
		respond(w, r, status, c.withPayment(r.Context(), view))
	case errors.Is(err, application.ErrIdempotencyConflict):
		problem(w, 409, "IDEMPOTENCY_CONFLICT", "Kunci sudah dipakai", "Kunci ini sudah dipakai untuk pesanan yang berbeda.")
	case errors.Is(err, application.ErrOrderingClosed), errors.Is(err, application.ErrNoOpenSession):
		problem(w, 409, "ORDERING_CLOSED", "Pemesanan tutup", "Saat ini kafe tidak menerima pesanan baru.")
	case errors.Is(err, application.ErrRepriceRequired):
		problem(w, 409, "REPRICE_REQUIRED", "Total berubah", "Harga atau ketersediaan menu berubah. Tinjau ulang pesanan Anda.")
	case errors.Is(err, application.ErrActiveUnpaidOrder):
		problem(w, 409, "ACTIVE_UNPAID_ORDER", "Masih ada pesanan belum lunas", "Selesaikan pesanan sebelumnya sebelum memesan lagi.")
	case errors.Is(err, application.ErrCheckoutExpired):
		problem(w, 409, "PAYMENT_WINDOW_EXPIRED", "Batas waktu habis", "Buat pesanan baru.")
	case errors.Is(err, application.ErrMenuUnavailable):
		field := "items"
		var gone application.ItemUnavailableError
		if errors.As(err, &gone) {
			field = fmt.Sprintf("items[%d].menu_id", gone.Index)
		}
		const detail = "Ada menu yang sudah habis atau tidak aktif."
		problemFields(w, 404, "NOT_FOUND", "Menu tidak tersedia", detail, []fieldError{{field, "ITEM_UNAVAILABLE", detail}})
	default:
		e := fieldError{Code: "ORDER_INVALID", Message: "Pesanan tidak dapat diproses."}
		var invalid application.InvalidOrderError
		if errors.As(err, &invalid) {
			e.Message = invalid.Detail
			e.Field = invalid.Field
			if invalid.Code != "" {
				e.Code = invalid.Code
			}
		}
		problemFields(w, 400, "INVALID_INPUT", "Data tidak valid", e.Message, []fieldError{e})
	}
}

func (c *customerAPI) listOrders(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	orders, next, err := c.services.Query.CustomerOrders(r.Context(), s.ID, after, limit)
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Pesanan tidak dapat dibaca.")
		return
	}
	out := map[string]any{"items": orders, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = signCursor(*next)
	}
	respond(w, r, 200, out)
}

// order answers 404 for both a missing order and another session's order: a
// guest must not be able to probe for order ids that are not theirs.
func (c *customerAPI) order(w http.ResponseWriter, r *http.Request, s application.CustomerSession) (*domain.Order, bool) {
	order, err := c.services.Query.Order(r.Context(), r.PathValue("id"), time.Now().UTC())
	if err != nil || order == nil || order.CustomerSessionID != s.ID {
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia untuk sesi ini.")
		return nil, false
	}
	return order, true
}

func (c *customerAPI) getOrder(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	view, err := c.services.Query.CustomerOrder(r.Context(), r.PathValue("id"), s.ID, time.Now().UTC())
	if err != nil {
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia untuk sesi ini.")
		return
	}
	respond(w, r, 200, c.withPayment(r.Context(), view))
}

// submission lets a guest whose reply was lost ask "did my order go through?".
// Not found means nothing was stored, so sending again is safe.
func (c *customerAPI) submission(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	view, err := c.services.Query.CustomerOrder(r.Context(), r.PathValue("id"), s.ID, time.Now().UTC())
	switch {
	case err == nil:
		respond(w, r, 200, map[string]any{"state": "created", "order": c.withPayment(r.Context(), view)})
	case errors.Is(err, application.ErrOrderNotFound):
		respond(w, r, 404, map[string]any{"state": "not_found"})
	default:
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia untuk sesi ini.")
	}
}

// receipt is the proof of payment, so it exists only once the money is verified.
func (c *customerAPI) receipt(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	receipt, err := c.services.Query.Receipt(r.Context(), r.PathValue("id"), s.ID, time.Now().UTC())
	switch {
	case err == nil:
		respond(w, r, 200, receipt)
	case errors.Is(err, application.ErrReceiptUnavailable):
		problem(w, 409, "RECEIPT_UNAVAILABLE", "Struk belum tersedia", "Struk tersedia setelah pembayaran terverifikasi.")
	case errors.Is(err, application.ErrOrderNotFound), errors.Is(err, application.ErrAccessExpired):
		problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia untuk sesi ini.")
	default:
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Struk tidak dapat dibaca.")
	}
}

func (c *customerAPI) claimPaid(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	order, ok := c.order(w, r, s)
	if !ok {
		return
	}
	updated, err := c.services.CustomerSession.ClaimPaid(r.Context(), order.ID, time.Now().UTC())
	switch {
	case err == nil:
		respond(w, r, 200, updated)
	case errors.Is(err, application.ErrCheckoutExpired):
		problem(w, 409, "PAYMENT_WINDOW_EXPIRED", "Batas waktu habis", "Buat pesanan baru.")
	case errors.Is(err, application.ErrNotAwaitingClaim):
		problem(w, 409, "CLAIM_INVALID", "Klaim tidak dapat diproses", "Status pesanan tidak mengizinkan klaim pembayaran.")
	default:
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Klaim tidak dapat diproses.")
	}
}
