package httpapi

import (
	"net/http"
	"time"

	"github.com/thekujie/server/internal/domain"
)

func (a *API) mountOps(mux *http.ServeMux) {
	mux.HandleFunc("GET /readyz", a.readyz)
	mux.HandleFunc("GET /api/v1/staff/history", a.history)
	mux.HandleFunc("POST /api/v1/admin/sessions/{session_id}/export", a.exportSession)
	mux.HandleFunc("POST /api/v1/admin/backups", a.runBackup)
	mux.HandleFunc("GET /api/v1/admin/operations/status", a.operationsStatus)
}

func (a *API) readyz(w http.ResponseWriter, r *http.Request) {
	if err := a.store.Ping(r.Context()); err != nil {
		problem(w, 503, "NOT_READY", "Layanan belum siap", "Penyimpanan tidak tersedia.")
		return
	}
	respond(w, r, 200, map[string]string{"status": "ready"})
}

// history returns one session ledger page. Cursor is an integer offset scoped
// to the selected session; stable enough because closed-session rows are immutable.
func (a *API) history(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	sessionID := r.URL.Query().Get("session_id")
	if sessionID == "" {
		problem(w, 400, "INVALID_INPUT", "Sesi wajib", "Pilih sesi untuk melihat riwayat.")
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Riwayat keuangan hanya untuk admin.")
		return
	}
	sess, err := a.memory.SessionByID(r.Context(), sessionID)
	if err != nil {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Riwayat sesi tidak tersedia.")
		return
	}
	report := a.sessionReport(r, sess)
	respond(w, r, 200, report)
}

func (a *API) sessionReport(r *http.Request, sess domain.OperationalSession) map[string]any {
	return map[string]any{
		"session":        sess,
		"orders":         a.customer().customers.OrdersBySession(r.Context(), sess.ID),
		"payments":       a.customer().customers.PaymentsForSession(r.Context(), sess.ID),
		"refunds":        a.customer().customers.RefundsForSession(r.Context(), sess.ID),
		"cash_movements": a.ledger().MovementsForSession(sess.ID),
	}
}

func (a *API) exportSession(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat mengekspor sesi.")
		return
	}
	sess, err := a.memory.SessionByID(r.Context(), r.PathValue("session_id"))
	if err != nil {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi tidak tersedia.")
		return
	}
	if sess.Status != domain.Closed {
		problem(w, 409, "SESSION_NOT_CLOSED", "Sesi belum ditutup", "Ekspor hanya setelah closing final.")
		return
	}
	if err := a.integrations.ExportSession(r.Context(), sess.ID, a.sessionReport(r, sess)); err != nil {
		// supporting integration failure never changes session/transaction state.
		problem(w, 502, "SHEETS_FAILED", "Ekspor gagal", "Sesi tetap aman. Periksa tujuan Sheets lalu coba ulang.")
		return
	}
	respond(w, r, 200, map[string]any{"session_id": sess.ID, "exported": true})
}

func (a *API) runBackup(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat menjalankan backup.")
		return
	}
	if a.memory == nil {
		problem(w, 501, "BACKUP_UNSUPPORTED", "Backup tidak tersedia", "Driver penyimpanan ini tidak didukung.")
		return
	}
	err := a.backup.Run(a.memory, a.customer().customers, a.ledger(), time.Now().UTC())
	if err != nil {
		_ = a.integrations.Alert(r.Context(), "backup", err.Error(), true)
		problem(w, 500, "BACKUP_FAILED", "Backup gagal", "Data transaksi tetap berjalan. Periksa penyimpanan backup.")
		return
	}
	_ = a.integrations.Alert(r.Context(), "backup", "backup berhasil kembali", false)
	respond(w, r, 201, map[string]any{"backed_up": true})
}

func (a *API) operationsStatus(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat melihat rincian operasi.")
		return
	}
	lastAt, lastErr := a.backup.Status()
	backup := map[string]any{"last_at": lastAt, "ok": lastErr == nil && !lastAt.IsZero()}
	if lastErr != nil {
		backup["error"] = lastErr.Error()
	}
	respond(w, r, 200, map[string]any{"backup": backup, "integrations": a.integrations.Status()})
}
