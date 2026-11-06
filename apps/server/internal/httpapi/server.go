package httpapi

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/ops"
	"github.com/thekujie/server/internal/store"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type API struct {
	store        store.Store
	memory       *store.MemoryStore
	logger       *slog.Logger
	cust         *customerAPI
	cash         *store.CashLedger
	integrations *ops.Integrations
	backup       *store.BackupManager
	stateFile    string
	persistMu    sync.Mutex
}

func NewRouter(logger *slog.Logger, stores ...store.Store) http.Handler {
	var s store.Store
	if len(stores) > 0 {
		s = stores[0]
	} else {
		s = store.NewMemory()
	}
	memory, _ := s.(*store.MemoryStore)
	integrations := ops.NewIntegrations(os.Getenv("SHEETS_WEBHOOK_URL"), os.Getenv("TELEGRAM_BOT_URL"), os.Getenv("TELEGRAM_CHAT_ID"))
	backupDir := os.Getenv("BACKUP_DIR")
	if backupDir == "" {
		backupDir = "data/backups"
	}
	cash := store.NewCashLedger()
	a := &API{store: s, memory: memory, logger: logger, cash: cash, integrations: integrations, backup: store.NewBackupManager(backupDir, nil), stateFile: os.Getenv("STATE_FILE")}
	a.cust = &customerAPI{API: a, customers: store.NewCustomerStore()}
	if a.stateFile != "" && memory != nil {
		if bundle, err := store.LoadBundle(a.stateFile); err == nil {
			if err := store.Restore(memory, a.cust.customers, cash, bundle); err != nil {
				logger.Error("state restore failed", "error", err)
			}
		} else if !os.IsNotExist(err) {
			logger.Error("state load failed", "error", err)
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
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
	var h http.Handler = mux
	if a.stateFile != "" && a.memory != nil {
		h = a.persistenceMiddleware(mux)
	}
	return recoverMiddleware(logger, loggingMiddleware(logger, h))
}

// persistenceMiddleware acknowledges a mutation only after its state is on
// disk (fsync via temp+rename): a client that saw success never loses data
// to a crash. Failures surface as 507 so staff retry instead of assuming.
func (a *API) persistenceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			next.ServeHTTP(w, r)
			return
		}
		buf := &bufferedResponse{header: http.Header{}, body: &bytes.Buffer{}}
		next.ServeHTTP(buf, r)
		if buf.status == 0 || buf.status < 200 || buf.status >= 300 {
			copyHeader(w, buf.header)
			w.WriteHeader(buf.status)
			_, _ = w.Write(buf.body.Bytes())
			return
		}
		a.persistMu.Lock()
		err := store.SaveBundle(a.stateFile, store.Snapshot(a.memory, a.customer().customers, a.ledger()))
		a.persistMu.Unlock()
		if err != nil {
			a.logger.Error("state persist failed", "error", err, "path", r.URL.Path)
			problem(w, 507, "PERSIST_FAILED", "Penyimpanan gagal", "Perubahan belum tersimpan. Coba ulang.")
			return
		}
		for k, vv := range buf.header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(buf.status)
		_, _ = w.Write(buf.body.Bytes())
	})
}

func copyHeader(dst http.ResponseWriter, src http.Header) {
	for k, vv := range src {
		for _, v := range vv {
			dst.Header().Add(k, v)
		}
	}
}

type bufferedResponse struct {
	header http.Header
	body   *bytes.Buffer
	status int
}

func (b *bufferedResponse) Header() http.Header { return b.header }
func (b *bufferedResponse) WriteHeader(code int) {
	if b.status == 0 {
		b.status = code
	}
}
func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}
func (b *bufferedResponse) Flush() {}
func requestID() string            { b := make([]byte, 16); _, _ = rand.Read(b); return hex.EncodeToString(b) }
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
func decode(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<20)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var trailing any
	if err := d.Decode(&trailing); err != io.EOF {
		return store.ErrInvalid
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
	u, err := a.store.UserByToken(r.Context(), token)
	if err != nil {
		problem(w, 401, "UNAUTHORIZED", "Akses ditolak", "Token tidak valid.")
		return domain.StaffUser{}, "", false
	}
	return u, token, true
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
	u, token, err := a.store.Login(r.Context(), p.Username, p.Password, time.Now().UTC())
	if errors.Is(err, store.ErrLocked) {
		problem(w, 429, "ACCOUNT_LOCKED", "Akun dijeda", "Coba lagi dalam lima menit.")
		return
	}
	if err != nil {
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
	_ = a.store.Logout(r.Context(), token)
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
	s, err := a.store.CurrentSession(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Sesi tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, s)
}
func (a *API) action(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var cmd store.Action
	if decode(r, &cmd) != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Format aksi tidak valid.")
		return
	}
	if strings.HasPrefix(cmd.Type, "catalog.") || cmd.Type == "table.upsert" {
		if u.Role != domain.Admin {
			problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat mengubah katalog dan meja.")
			return
		}
	}
	result, err := a.store.ApplyAction(r.Context(), u, cmd)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrIdempotency):
			problem(w, 409, "IDEMPOTENCY_KEY_REUSED", "Aksi sudah dipakai", "ID aksi telah digunakan untuk isi yang berbeda.")
		case errors.Is(err, store.ErrConflict):
			problem(w, 409, "VERSION_CONFLICT", "Data berubah", "Muat data terbaru lalu ulangi dengan ID aksi baru.")
		case errors.Is(err, store.ErrNotFound):
			problem(w, 404, "NOT_FOUND", "Data tidak ditemukan", "Data yang diminta tidak tersedia.")
		case errors.Is(err, store.ErrInvalid):
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi aksi.")
		default:
			problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Aksi tidak dapat diproses.")
		}
		return
	}
	if cmd.Type == "session.open" {
		var p struct {
			CashAccountID    string `json:"cash_account_id"`
			PhysicalAmountRp int64  `json:"physical_amount_rp"`
			DifferenceReason string `json:"difference_reason"`
		}
		if json.Unmarshal(cmd.Payload, &p) == nil && p.CashAccountID != "" {
			if _, err := a.ledger().OpenSessionDrawer(r.Context(), p.CashAccountID, p.PhysicalAmountRp, sessionIDOf(result), u.ID, time.Now().UTC()); err == nil && p.DifferenceReason != "" {
				// opening difference reason is kept on the count record for admin review
				n := len(a.ledger().Counts)
				if n > 0 {
					a.ledger().Counts[n-1].Reason = p.DifferenceReason
				}
			}
		}
	}
	a.feed().Append(cmd.Type, cmd.ID, 0, result)
	respond(w, r, 200, result)
}

func sessionIDOf(result any) string {
	if s, ok := result.(domain.OperationalSession); ok {
		return s.ID
	}
	return ""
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
