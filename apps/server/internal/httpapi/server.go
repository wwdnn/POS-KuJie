package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/ops"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

type readinessChecker interface {
	Ping(context.Context) error
}

type API struct {
	services     *application.Services
	readiness    readinessChecker
	logger       *slog.Logger
	cust         *customerAPI
	integrations *ops.Integrations
	logins       *loginLimiter
	// qrisSaleOff is the capability switch for new POS QRIS sales. Existing
	// orders stay readable and verifiable; only creation stops.
	qrisSaleOff bool
	// printOff stops new print records from devices. History stays readable.
	printOff bool
	// qris is the official recipient shown on the customer payment page; nil when not configured.
	qris *qrisConfig
	// publicBase is the validated PUBLIC_BASE_URL ("" = unset); prodEnv forbids falling back to the request origin.
	publicBaseURL string
	prodEnv       bool
}

// NewRouterWithServices is the only entry point: every handler reaches storage
// through use cases, so the HTTP layer holds no persistence of its own.
func NewRouterWithServices(logger *slog.Logger, services *application.Services, readiness readinessChecker) http.Handler {
	a := &API{
		services:      services,
		readiness:     readiness,
		logger:        logger,
		integrations:  ops.NewIntegrations(os.Getenv("SHEETS_WEBHOOK_URL"), os.Getenv("TELEGRAM_BOT_URL"), os.Getenv("TELEGRAM_CHAT_ID")),
		logins:        newLoginLimiter(),
		qrisSaleOff:   os.Getenv("POS_QRIS_ENABLED") == "false",
		printOff:      os.Getenv("PRINT_AUDIT_ENABLED") == "false",
		publicBaseURL: publicBaseFromEnv(),
		prodEnv:       os.Getenv("APP_ENV") == "production",
		qris:          loadQRIS(os.Getenv("QRIS_MERCHANT_NAME"), os.Getenv("QRIS_IMAGE_FILE")),
	}
	a.cust = &customerAPI{API: a}
	return a.routes(logger)
}

// Build is the release version, set at link time with -X; deploy smoke tests compare it.
var Build = "dev"

func (a *API) routes(logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"api": "v1", "build": Build})
	})
	mux.HandleFunc("POST /api/v1/staff/auth/login", a.login)
	mux.HandleFunc("POST /api/v1/staff/auth/logout", a.logout)
	mux.HandleFunc("GET /api/v1/staff/me", a.me)
	mux.HandleFunc("GET /api/v1/staff/operational-sessions/current", a.current)
	mux.HandleFunc("POST /api/v1/staff/actions", a.action)
	a.mountCustomer(mux)
	a.mountVerify(mux)
	a.mountStaffOrders(mux)
	a.mountP4Staff(mux)
	a.mountSync(mux)
	a.mountCash(mux)
	a.mountOps(mux)
	a.mountMedia(mux)
	a.mountPrint(mux)
	a.mountUsers(mux)
	a.mountBranding(mux)
	var h http.Handler = mux
	return recoverMiddleware(logger, loggingMiddleware(logger, gzipCatalog(h)))
}

func requestID() string { b := make([]byte, 16); _, _ = rand.Read(b); return hex.EncodeToString(b) }
func respond(w http.ResponseWriter, r *http.Request, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data, "meta": map[string]any{"server_time": time.Now().UTC().Format(time.RFC3339), "request_id": requestID()}})
}
func problem(w http.ResponseWriter, status int, code, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "https://thekujie.local/problems/" + strings.ToLower(code), "title": title, "status": status, "detail": detail, "code": code})
}

// fieldError is one entry of the optional errors[] list on a problem body.
type fieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// problemFields is problem plus errors[]; old clients keep reading code/detail.
func problemFields(w http.ResponseWriter, status int, code, title, detail string, errs []fieldError) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "https://thekujie.local/problems/" + strings.ToLower(code), "title": title, "status": status, "detail": detail, "code": code, "errors": errs})
}
func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		return application.ErrInvalidAction
	}
	return nil
}
func (a *API) auth(w http.ResponseWriter, r *http.Request) (domain.StaffUser, string, bool) {
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		problem(w, 401, "UNAUTHORIZED", "Akses ditolak", "Token tidak tersedia.")
		return domain.StaffUser{}, "", false
	}
	token := strings.TrimPrefix(header, "Bearer ")
	u, err := a.services.Auth.Authenticate(r.Context(), token, time.Now().UTC())
	if err != nil {
		problem(w, 401, "UNAUTHORIZED", "Akses ditolak", "Token tidak valid.")
		return domain.StaffUser{}, "", false
	}
	return u, token, true
}

// loginLimiter throttles password guessing per client address: username
// lockout alone lets an attacker rotate usernames from the same machine.
type loginLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	max     int
	buckets map[string]loginBucket
}

type loginBucket struct {
	count int
	start time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{window: 5 * time.Minute, max: 20, buckets: map[string]loginBucket{}}
}

// allow reports whether the attempt may proceed, and how long to wait if not.
func (l *loginLimiter) allow(client string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[client]
	if b.start.IsZero() || now.Sub(b.start) >= l.window {
		b = loginBucket{start: now}
	}
	b.count++
	l.buckets[client] = b
	if b.count > l.max {
		return false, l.window - now.Sub(b.start)
	}
	return true, 0
}

func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func retryAfter(w http.ResponseWriter, d time.Duration) {
	seconds := int(d.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(seconds))
}

func (a *API) login(w http.ResponseWriter, r *http.Request) {
	var p struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if decode(r, &p) != nil || p.Username == "" || p.Password == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Username dan kata sandi wajib diisi.")
		return
	}
	now := time.Now().UTC()
	if ok, wait := a.logins.allow(clientAddr(r), now); !ok {
		retryAfter(w, wait)
		problem(w, 429, "RATE_LIMITED", "Terlalu banyak percobaan", "Coba lagi beberapa saat lagi.")
		return
	}
	token := randomToken()
	u, err := a.services.Auth.Login(r.Context(), application.LoginCommand{
		SessionID: randomToken(), Username: p.Username, Password: p.Password,
		Token: token, DeviceID: r.Header.Get("X-Device-Id"), At: now,
	})
	if errors.Is(err, application.ErrAccountLocked) {
		retryAfter(w, 5*time.Minute)
		problem(w, 429, "RATE_LIMITED", "Terlalu banyak percobaan", "Coba lagi beberapa saat lagi.")
		return
	}
	if err != nil {
		// identical for unknown, wrong password, and deactivated accounts so
		// the response cannot be used to enumerate staff usernames
		problem(w, 401, "INVALID_CREDENTIALS", "Login gagal", "Username atau kata sandi salah.")
		return
	}
	respond(w, r, 200, map[string]any{"token": token, "user": u})
}
func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	_, token, ok := a.auth(w, r)
	if !ok {
		return
	}
	_ = a.services.Auth.Logout(r.Context(), token, time.Now().UTC())
	respond(w, r, 200, map[string]bool{"logged_out": true})
}
func (a *API) me(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if ok {
		respond(w, r, 200, u)
	}
}
func (a *API) current(w http.ResponseWriter, r *http.Request) {
	_, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	session, err := a.services.OperationalSession.Current(r.Context())
	if errors.Is(err, application.ErrNoOpenSession) {
		// Absence is a normal state: clients must overwrite any cached session with it.
		respond(w, r, 200, domain.OperationalSession{Status: domain.NotOpen})
		return
	}
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Sesi tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, session)
}
func (a *API) action(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var cmd struct {
		ID         string          `json:"action_id"`
		Type       string          `json:"type"`
		Payload    json.RawMessage `json:"payload"`
		OccurredAt time.Time       `json:"occurred_at"`
	}
	if decode(r, &cmd) != nil || cmd.ID == "" || cmd.Type == "" || len(cmd.Payload) == 0 {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Format aksi tidak valid.")
		return
	}
	if !roleMayAct(u.Role, cmd.Type) {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Aksi ini hanya untuk admin.")
		return
	}
	// Every action is funnelled through one idempotent envelope so a tablet
	// that resends after a dropped reply gets the first answer back instead
	// of opening a second shift or applying a price change twice.
	result, err := a.services.Action.Execute(r.Context(), application.ActionCommand{
		ScopeType: "staff", ScopeID: u.ID, ActionID: cmd.ID, Type: cmd.Type,
		ActorID: u.ID, ActorRole: string(u.Role), Request: cmd.Payload,
		EntityType: entityTypeOf(cmd.Type), EntityID: cmd.ID, Redact: redactorFor(cmd.Type),
	}, func(ctx context.Context) (json.RawMessage, error) {
		ctx = context.WithValue(ctx, baseKey{}, a.baseFor(r))
		return a.applyStaffAction(ctx, u, cmd.Type, cmd.Payload)
	})
	if err != nil {
		switch {
		case errors.Is(err, application.ErrActionIDReused):
			problem(w, 409, "IDEMPOTENCY_KEY_REUSED", "Aksi sudah dipakai", "ID aksi telah digunakan untuk isi yang berbeda.")
		case errors.Is(err, application.ErrVersionConflict), errors.Is(err, application.ErrInvalidSession), errors.Is(err, application.ErrSessionAlreadyOpen):
			problem(w, 409, "VERSION_CONFLICT", "Data berubah", "Muat data terbaru lalu ulangi dengan ID aksi baru.")
		case errors.Is(err, application.ErrInvalidCatalog), errors.Is(err, application.ErrInvalidAction), errors.Is(err, application.ErrInvalidOrder):
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi aksi.")
		case errors.Is(err, application.ErrQuarantineNotFound):
			problem(w, 404, "NOT_FOUND", "Aksi tidak ditemukan", "Aksi karantina tidak ada.")
		case errors.Is(err, application.ErrQuarantineResolved):
			problem(w, 409, "ALREADY_RESOLVED", "Sudah diputuskan", "Aksi karantina sudah diputuskan.")
		case errors.Is(err, application.ErrNotAwaitingKitchen):
			problem(w, 409, "NOT_AWAITING_KITCHEN", "Bukan reserve menunggu dapur", "Pesanan bukan reserve yang menunggu konfirmasi dapur.")
		case errors.Is(err, application.ErrNotReserve):
			problem(w, 409, "NOT_RESERVE", "Bukan reserve lunas", "Pesanan bukan reserve yang sudah lunas dan menunggu dilepas.")
		case errors.Is(err, application.ErrAccountExists):
			problem(w, 409, "ACCOUNT_EXISTS", "Tempat uang sudah ada", "Pakai ID lain.")
		case errors.Is(err, application.ErrInvalidCash):
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi aksi.")
		case errors.Is(err, application.ErrOrderNotFound):
			problem(w, 404, "NOT_FOUND", "Pesanan tidak ditemukan", "Pesanan tidak tersedia.")
		case errors.Is(err, application.ErrInvalidCustomerLabel):
			problem(w, 400, "INVALID_CUSTOMER_LABEL", "Identitas pesanan tidak valid", "Isi nomor meja atau nama pelanggan, 1 sampai 60 karakter.")
		case errors.Is(err, application.ErrCapabilityOff):
			problem(w, 503, "CAPABILITY_OFF", "Fitur dimatikan", "Penjualan QRIS kasir sedang dimatikan.")
		case errors.Is(err, application.ErrOrderingClosed), errors.Is(err, application.ErrNoOpenSession):
			problem(w, 409, "ORDERING_CLOSED", "Pemesanan ditutup", "Tidak ada shift yang menerima pesanan.")
		case errors.Is(err, application.ErrRepriceRequired):
			problem(w, 409, "REPRICE_REQUIRED", "Harga berubah", "Muat ulang katalog lalu hitung ulang.")
		case errors.Is(err, application.ErrMenuUnavailable):
			problem(w, 409, "MENU_UNAVAILABLE", "Menu tidak tersedia", "Ada menu yang habis atau nonaktif.")
		default:
			a.logger.Error("staff action failed", "type", cmd.Type, "error", err)
			problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Aksi tidak dapat diproses.")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_ = json.NewEncoder(w).Encode(map[string]any{"data": json.RawMessage(result.Response), "meta": map[string]any{"server_time": time.Now().UTC().Format(time.RFC3339), "request_id": requestID()}})
}

// staffActionCashier is the allowlist of action types a cashier may send; admin may send every
// type. Anything not listed (including future types and unknown ones) is admin-only by default.
// true = cashier allowed, false = admin only. Keep in step with applyStaffAction.
var staffActionCashier = map[string]bool{
	"session.open": true, "session.stop_orders": true, "session.resume_orders": true, "session.close": true,
	"reserve.release": true, "reserve.confirm": true, "order.create_qris_sale": true, "menu.set_availability": true,
	"cash.create_account": false, "sync.resolve_quarantine": false, "catalog.set_menu_active": false, "catalog.copy_option_group": false,
	"catalog.upsert_category": false, "catalog.upsert_work_group": false, "catalog.upsert_menu": false,
	"catalog.upsert_option_group": false, "table.set_active": false, "table.regenerate_qr": false,
	"table.upsert": false, "settings.update_rounding": false, "group.ticket_update": false,
}

func roleMayAct(role domain.Role, actionType string) bool {
	return role == domain.Admin || role == domain.Cashier && staffActionCashier[actionType]
}

// redactorFor drops table QR secrets (token "code", "qr_url") from what is stored for replay,
// change_log and audit; the live reply to the admin still carries them.
func redactorFor(actionType string) func(json.RawMessage) json.RawMessage {
	if !strings.HasPrefix(actionType, "table.") {
		return nil
	}
	return func(raw json.RawMessage) json.RawMessage {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return raw
		}
		delete(m, "code")
		delete(m, "qr_url")
		out, err := json.Marshal(m)
		if err != nil {
			return raw
		}
		return out
	}
}

func entityTypeOf(actionType string) string {
	if i := strings.Index(actionType, "."); i > 0 {
		return actionType[:i]
	}
	return "staff"
}

// applyStaffAction holds the per-type branch. It returns the JSON the client
// sees, which the action envelope also stores, so a replay answers with the
// exact bytes of the first attempt.
func (a *API) applyStaffAction(ctx context.Context, u domain.StaffUser, actionType string, payload json.RawMessage) (json.RawMessage, error) {
	switch actionType {
	case "session.open":
		var p struct {
			SessionID        string `json:"session_id"`
			CashAccountID    string `json:"cash_account_id"`
			PhysicalAmountRp int64  `json:"physical_amount_rp"`
			DifferenceReason string `json:"difference_reason"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		session, err := a.services.OperationalSession.Open(ctx, application.OpenSessionCommand{
			SessionID: p.SessionID, MovementID: p.SessionID + "-opening", CashAccountID: p.CashAccountID,
			PhysicalAmountRp: p.PhysicalAmountRp, DifferenceReason: p.DifferenceReason,
			ActorID: u.ID, ActorRole: string(u.Role), At: time.Now().UTC(),
		})
		return marshalResult(session, err)
	case "session.stop_orders":
		var p struct {
			SessionID       string `json:"session_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		session, err := a.services.OperationalSession.StopAccepting(ctx, p.SessionID, p.ExpectedVersion, time.Now().UTC())
		return marshalResult(session, err)
	case "session.resume_orders":
		var p struct {
			SessionID       string `json:"session_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		session, err := a.services.OperationalSession.ResumeAccepting(ctx, p.SessionID, p.ExpectedVersion, time.Now().UTC())
		return marshalResult(session, err)
	case "reserve.release":
		var p struct {
			OrderID         string `json:"order_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || p.OrderID == "" {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.Payment.ReleaseReserve(ctx, p.OrderID, p.ExpectedVersion))
	case "reserve.confirm": // FR20: kitchen confirms item availability, or lists the unavailable lines
		var p struct {
			OrderID            string   `json:"order_id"`
			ExpectedVersion    int64    `json:"expected_version"`
			UnavailableItemIDs []string `json:"unavailable_item_ids"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || p.OrderID == "" {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.Reserve.ConfirmReserve(ctx, application.ConfirmReserveCommand{
			OrderID: p.OrderID, ExpectedVersion: p.ExpectedVersion, UnavailableItemIDs: p.UnavailableItemIDs,
			ActorID: u.ID, At: time.Now().UTC(),
		}))
	case "sync.resolve_quarantine": // FR96: admin only (not in staffActionCashier)
		var p struct {
			ActionID string `json:"action_id"`
			Decision string `json:"decision"`
			Note     string `json:"note"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || len(p.Note) > 500 {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.Quarantine.Resolve(ctx, p.ActionID, p.Decision, u.ID, p.Note, time.Now().UTC()))
	case "cash.create_account":
		var p struct {
			AccountID string `json:"cash_account_id"`
			Name      string `json:"name"`
			Kind      string `json:"kind"`
			OpeningRp int64  `json:"opening_rp"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.Cash.CreateAccount(ctx, application.CreateCashAccountCommand{
			AccountID: p.AccountID, Name: p.Name, Kind: p.Kind, OpeningRp: p.OpeningRp,
			ActorID: u.ID, ActorRole: string(u.Role), At: time.Now().UTC()}))
	case "catalog.set_menu_active":
		var p struct {
			MenuID          string `json:"menu_id"`
			Active          *bool  `json:"active"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || p.Active == nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.CatalogAdmin.SetActive(ctx, p.MenuID, *p.Active, p.ExpectedVersion))
	case "catalog.copy_option_group":
		var p struct {
			SourceGroupID string `json:"source_group_id"`
			GroupID       string `json:"group_id"`
			Name          string `json:"name"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.CatalogAdmin.CopyOptionGroup(ctx, p.SourceGroupID, p.GroupID, p.Name))
	case "session.close":
		var p struct {
			SessionID        string                        `json:"session_id"`
			ExpectedVersion  int64                         `json:"expected_version"`
			FinalCountID     string                        `json:"final_count_id"`
			ReserveDecisions []application.ReserveDecision `json:"reserve_decisions"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || p.FinalCountID == "" {
			return nil, application.ErrInvalidAction
		}
		for i := range p.ReserveDecisions {
			if p.ReserveDecisions[i].RefundID == "" {
				p.ReserveDecisions[i].RefundID = randomToken()
			}
		}
		session, err := a.services.OperationalSession.Close(ctx, p.SessionID, p.ExpectedVersion, p.FinalCountID, p.ReserveDecisions, u.ID, time.Now().UTC())
		return marshalResult(session, err)
	case "order.create_qris_sale":
		if a.qrisSaleOff {
			return nil, application.ErrCapabilityOff
		}
		var p struct {
			OrderID         string             `json:"order_id"`
			ServiceType     domain.ServiceType `json:"service_type"`
			CustomerLabel   *string            `json:"customer_label"`
			AcceptedTotalRp int64              `json:"accepted_total_rp"`
			Items           []struct {
				MenuID    string   `json:"menu_id"`
				Quantity  int      `json:"quantity"`
				OptionIDs []string `json:"option_ids"`
				Notes     string   `json:"notes"`
			} `json:"items"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		label, err := application.CustomerLabel(p.CustomerLabel, false)
		if err != nil {
			return nil, err
		}
		command := application.QRISSaleCommand{CustomerLabel: label, OrderID: p.OrderID, ServiceType: p.ServiceType, AcceptedTotalRp: p.AcceptedTotalRp, Now: time.Now().UTC()}
		for index, item := range p.Items {
			command.Items = append(command.Items, application.CashSaleItem{
				ItemID: fmt.Sprintf("%s-%d", p.OrderID, index+1), MenuID: item.MenuID,
				Quantity: item.Quantity, OptionIDs: item.OptionIDs, Notes: item.Notes,
			})
		}
		return marshalResult(a.services.CashSale.CreateQRISSale(ctx, command))
	case "catalog.upsert_category":
		var p domain.MenuCategory
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.CatalogAdmin.UpsertCategory(ctx, p))
	case "catalog.upsert_work_group":
		var p domain.WorkGroup
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.CatalogAdmin.UpsertWorkGroup(ctx, p))
	case "catalog.upsert_menu":
		var p domain.MenuItem
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.CatalogAdmin.UpsertMenuItem(ctx, p))
	case "catalog.upsert_option_group":
		var p domain.OptionGroup
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.CatalogAdmin.UpsertOptionGroup(ctx, p))
	case "table.set_active":
		var p struct {
			TableID         string `json:"table_id"`
			Active          *bool  `json:"active"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || p.Active == nil {
			return nil, application.ErrInvalidAction
		}
		t, err := a.services.CatalogAdmin.SetTableActive(ctx, p.TableID, *p.Active, p.ExpectedVersion)
		return tableResult(ctx, t, err)
	case "table.regenerate_qr":
		var p struct {
			TableID         string `json:"table_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		t, err := a.services.CatalogAdmin.RegenerateTableQR(ctx, p.TableID, p.ExpectedVersion)
		return tableResult(ctx, t, err)
	case "table.upsert":
		var p struct {
			ID      string `json:"table_id"`
			Name    string `json:"name"`
			Code    string `json:"code"`
			Active  *bool  `json:"active"`
			Version int64  `json:"version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		t, err := a.services.CatalogAdmin.UpsertTable(ctx, domain.Table{ID: p.ID, Name: p.Name, Code: p.Code, Version: p.Version}, p.Active)
		return tableResult(ctx, t, err)
	case "group.ticket_update":
		var p struct {
			GroupID          string `json:"group_id"`
			Title            string `json:"title"`
			Footer           string `json:"footer"`
			ExpectedRevision *int64 `json:"expected_revision"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || p.ExpectedRevision == nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.Branding.SetTicketTemplate(ctx, p.GroupID, p.Title, p.Footer, *p.ExpectedRevision, u.ID))
	case "menu.set_availability":
		var p struct {
			MenuID          string `json:"menu_id"`
			Available       *bool  `json:"available"`
			SoldOut         *bool  `json:"sold_out"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || (p.Available == nil && p.SoldOut == nil) {
			return nil, application.ErrInvalidAction
		}
		available := p.Available != nil && *p.Available
		if p.Available == nil {
			available = !*p.SoldOut
		}
		return marshalResult(a.services.CatalogAdmin.SetAvailability(ctx, p.MenuID, available, p.ExpectedVersion))
	case "settings.update_rounding":
		var p domain.RoundingSettings
		if err := json.Unmarshal(payload, &p); err != nil {
			return nil, application.ErrInvalidAction
		}
		return marshalResult(a.services.Settings.Update(ctx, p))
	default:
		return nil, application.ErrInvalidAction
	}
}

func marshalResult[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func loggingMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		logger.Info("request", "method", r.Method, "path", r.URL.Path, "duration", time.Since(start))
	})
}
func recoverMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Error("request panic", "error", recovered)
				problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Permintaan gagal diproses.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
