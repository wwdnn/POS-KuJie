package httpapi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func (a *API) mountUsers(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/users", a.listUsers)
	mux.HandleFunc("POST /api/v1/admin/users", a.createUser)
	mux.HandleFunc("PATCH /api/v1/admin/users/{user_id}", a.updateUser)
	mux.HandleFunc("POST /api/v1/admin/users/{user_id}/reset-password", a.resetPassword)
	mux.HandleFunc("GET /api/v1/staff/operational-sessions", a.sessionHistory)
	// Masters feed the admin editors. Mutations stay on POST /staff/actions
	// (catalog.upsert_category / catalog.upsert_work_group), which is already
	// admin-gated and idempotent; a second write path is not wanted.
	mux.HandleFunc("GET /api/v1/admin/catalog/categories", a.adminCategories)
	mux.HandleFunc("GET /api/v1/admin/catalog/work-groups", a.adminWorkGroups)
	mux.HandleFunc("GET /api/v1/admin/catalog/menu-items", a.adminMenuItems)
	mux.HandleFunc("GET /api/v1/admin/catalog/option-groups", a.adminOptionGroups)
}

func (a *API) adminMenuItems(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	items, err := a.services.Catalog.AdminMenuItems(r.Context())
	if err != nil {
		a.logger.Error("admin menu items failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Terjadi kesalahan", "Coba lagi.")
		return
	}
	respond(w, r, 200, map[string]any{"menu_items": items})
}

func (a *API) adminOptionGroups(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	groups, err := a.services.Catalog.AdminOptionGroups(r.Context())
	if err != nil {
		a.logger.Error("admin option groups failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Terjadi kesalahan", "Coba lagi.")
		return
	}
	respond(w, r, 200, map[string]any{"option_groups": groups})
}

// admin runs the shared gate for every user-management route.
func (a *API) admin(w http.ResponseWriter, r *http.Request) (domain.StaffUser, bool) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return u, false
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat mengelola pengguna.")
		return u, false
	}
	return u, true
}

func (a *API) userError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrInvalidUser):
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa username, nama, peran, dan kata sandi (8 sampai 72 karakter).")
	case errors.Is(err, application.ErrUserNotFound):
		problem(w, 404, "NOT_FOUND", "Pengguna tidak ditemukan", "Pengguna tidak tersedia.")
	case errors.Is(err, application.ErrUsernameTaken), errors.Is(err, application.ErrUserIDConflict):
		problem(w, 409, "USERNAME_TAKEN", "Username dipakai", "Pilih username lain.")
	case errors.Is(err, application.ErrSelfLockout):
		problem(w, 409, "SELF_LOCKOUT", "Tidak diizinkan", "Admin tidak dapat menonaktifkan atau menurunkan dirinya sendiri.")
	case errors.Is(err, application.ErrLastAdmin):
		problem(w, 409, "LAST_ADMIN", "Tidak diizinkan", "Minimal satu admin aktif harus tersisa.")
	default:
		a.logger.Error("user admin failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Terjadi kesalahan", "Coba lagi.")
	}
}

func (a *API) listUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	users, err := a.services.UserAdmin.List(r.Context())
	if err != nil {
		a.userError(w, err)
		return
	}
	respond(w, r, 200, map[string]any{"users": users})
}

func (a *API) adminCategories(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	categories, _, err := a.services.Catalog.AdminMasters(r.Context())
	if err != nil {
		a.logger.Error("admin categories failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Terjadi kesalahan", "Coba lagi.")
		return
	}
	respond(w, r, 200, map[string]any{"categories": categories})
}

func (a *API) adminWorkGroups(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.admin(w, r); !ok {
		return
	}
	_, groups, err := a.services.Catalog.AdminMasters(r.Context())
	if err != nil {
		a.logger.Error("admin work groups failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Terjadi kesalahan", "Coba lagi.")
		return
	}
	respond(w, r, 200, map[string]any{"work_groups": groups})
}

func (a *API) createUser(w http.ResponseWriter, r *http.Request) {
	u, ok := a.admin(w, r)
	if !ok {
		return
	}
	var p struct {
		ID       string      `json:"user_id"`
		Username string      `json:"username"`
		Name     string      `json:"name"`
		Role     domain.Role `json:"role"`
		Password string      `json:"password"`
	}
	if decode(r, &p) != nil {
		a.userError(w, application.ErrInvalidUser)
		return
	}
	user, err := a.services.UserAdmin.Create(r.Context(), application.CreateUserCommand{
		ID: p.ID, Username: p.Username, Name: p.Name, Role: p.Role, Password: p.Password,
		ActorID: u.ID, ActorRole: string(u.Role),
	})
	switch {
	case errors.Is(err, application.ErrDuplicateUser):
		respond(w, r, 200, user)
	case err != nil:
		a.userError(w, err)
	default:
		respond(w, r, 201, user)
	}
}

func (a *API) updateUser(w http.ResponseWriter, r *http.Request) {
	u, ok := a.admin(w, r)
	if !ok {
		return
	}
	var p struct {
		Name   *string      `json:"name"`
		Role   *domain.Role `json:"role"`
		Active *bool        `json:"active"`
	}
	if decode(r, &p) != nil {
		a.userError(w, application.ErrInvalidUser)
		return
	}
	user, err := a.services.UserAdmin.Update(r.Context(), application.UpdateUserCommand{
		ID: r.PathValue("user_id"), Name: p.Name, Role: p.Role, Active: p.Active,
		ActorID: u.ID, ActorRole: string(u.Role), At: time.Now(),
	})
	if err != nil {
		a.userError(w, err)
		return
	}
	respond(w, r, 200, user)
}

func (a *API) resetPassword(w http.ResponseWriter, r *http.Request) {
	u, ok := a.admin(w, r)
	if !ok {
		return
	}
	var p struct {
		Password string `json:"password"`
	}
	if decode(r, &p) != nil {
		a.userError(w, application.ErrInvalidUser)
		return
	}
	err := a.services.UserAdmin.ResetPassword(r.Context(), application.ResetPasswordCommand{
		ID: r.PathValue("user_id"), Password: p.Password, ActorID: u.ID, ActorRole: string(u.Role), At: time.Now(),
	})
	if err != nil {
		a.userError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// cursorKey signs history cursors. Set CURSOR_SECRET so cursors survive a
// restart; without it a random key lives for one process.
// ponytail: per-process fallback key, a restart invalidates open cursors (400, client restarts the list).
var cursorKey = func() []byte {
	if s := os.Getenv("CURSOR_SECRET"); s != "" {
		return []byte(s)
	}
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return k
}()

func signCursor(c application.Cursor) string {
	raw, _ := json.Marshal(c)
	mac := hmac.New(sha256.New, cursorKey)
	mac.Write(raw)
	return base64.RawURLEncoding.EncodeToString(raw) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func parseCursor(s string) (*application.Cursor, bool) {
	body, sig, found := strings.Cut(s, ".")
	if !found {
		return nil, false
	}
	raw, err1 := base64.RawURLEncoding.DecodeString(body)
	got, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil {
		return nil, false
	}
	mac := hmac.New(sha256.New, cursorKey)
	mac.Write(raw)
	if !hmac.Equal(got, mac.Sum(nil)) {
		return nil, false
	}
	var c application.Cursor
	if json.Unmarshal(raw, &c) != nil || c.ID == "" {
		return nil, false
	}
	return &c, true
}

// sessionHistory lists shifts newest first. Both roles see the shift itself;
// who opened and closed it is admin only.
func (a *API) sessionHistory(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	rows, next, err := a.services.OperationalSession.History(r.Context(), after, limit)
	if err != nil {
		a.logger.Error("session history failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Terjadi kesalahan", "Coba lagi.")
		return
	}
	if u.Role != domain.Admin {
		for i := range rows {
			rows[i].OpenedBy, rows[i].ClosedBy = "", ""
		}
	}
	out := map[string]any{"sessions": rows, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = signCursor(*next)
	}
	respond(w, r, 200, out)
}

// pageParams reads the shared keyset parameters: limit 1..100 (default 50) and
// a signed cursor. It answers 400 itself when either is bad.
func pageParams(w http.ResponseWriter, r *http.Request) (int, *application.Cursor, bool) {
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Limit harus 1 sampai 100.")
			return 0, nil, false
		}
		limit = n
	}
	var after *application.Cursor
	if v := r.URL.Query().Get("cursor"); v != "" {
		c, ok := parseCursor(v)
		if !ok {
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Cursor tidak valid.")
			return 0, nil, false
		}
		after = c
	}
	return limit, after, true
}
