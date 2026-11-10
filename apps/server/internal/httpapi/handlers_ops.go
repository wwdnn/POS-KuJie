package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/ops"
)

func (a *API) mountOps(mux *http.ServeMux) {
	mux.HandleFunc("GET /readyz", a.readyz)
	mux.HandleFunc("GET /api/v1/staff/history", a.history)
	mux.HandleFunc("GET /api/v1/staff/transactions", a.staffTransactions)
	mux.HandleFunc("POST /api/v1/admin/sessions/{session_id}/export", a.exportSession)
	mux.HandleFunc("POST /api/v1/admin/backups", a.runBackup)
	mux.HandleFunc("GET /api/v1/admin/operations/status", a.operationsStatus)
}

func (a *API) readyz(w http.ResponseWriter, r *http.Request) {
	if err := a.readiness.Ping(r.Context()); err != nil {
		problem(w, 503, "NOT_READY", "Layanan belum siap", "Penyimpanan tidak tersedia.")
		return
	}
	if err := a.services.Media.Writable(); err != nil {
		problem(w, 503, "NOT_READY", "Layanan belum siap", "Penyimpanan media tidak dapat ditulis.")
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
	report, err := a.sessionReport(r, sessionID)
	if err != nil {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Riwayat sesi tidak tersedia.")
		return
	}
	respond(w, r, 200, report)
}

// sessionReport is the one shape both the history screen and the export use,
// so what an admin reads on screen is exactly what leaves the building.
func (a *API) sessionReport(r *http.Request, sessionID string) (map[string]any, error) {
	session, err := a.services.OperationalSession.ByID(r.Context(), sessionID)
	if err != nil {
		return nil, err
	}
	payments, refunds, err := a.services.Query.SessionMoney(r.Context(), sessionID)
	if err != nil {
		return nil, err
	}
	movements, err := a.services.Cash.MovementsForSession(r.Context(), sessionID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"session":        session,
		"payments":       payments,
		"refunds":        refunds,
		"cash_movements": movements,
	}, nil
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
	sessionID := r.PathValue("session_id")
	session, err := a.services.OperationalSession.ByID(r.Context(), sessionID)
	if err != nil {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi tidak tersedia.")
		return
	}
	if session.Status != domain.Closed {
		problem(w, 409, "SESSION_NOT_CLOSED", "Sesi belum ditutup", "Ekspor hanya setelah closing final.")
		return
	}
	report, err := a.sessionReport(r, sessionID)
	if err != nil {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi tidak tersedia.")
		return
	}
	// The export is queued, not sent: Sheets being down never fails this request
	// or touches the closed session. The job id is the session id, so asking twice
	// queues once and the worker sends it under one Idempotency-Key.
	payload, err := json.Marshal(map[string]any{"session_id": sessionID, "report": report})
	if err == nil {
		err = a.services.Outbox.Enqueue(r.Context(), application.OutboxJob{ID: "export:" + sessionID, Kind: ops.KindSheetsExport, Payload: payload})
	}
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Ekspor belum bisa diantre. Coba lagi.")
		return
	}
	respond(w, r, 202, map[string]any{"session_id": sessionID, "queued": true})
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
	// ponytail: on PostgreSQL the database is the backup surface (pg_dump,
	// WAL archiving), run by the operator outside this process. Wire this to
	// a pg_dump job once the deployment manifests exist.
	problem(w, 501, "BACKUP_UNSUPPORTED", "Backup tidak tersedia", "Backup basis data dijalankan di luar aplikasi.")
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
	// ponytail: backup health lives with the operator's pg_dump job, not here.
	// Surface it once that job reports status somewhere this process can read.
	respond(w, r, 200, map[string]any{
		"backup":       map[string]any{"managed_externally": true},
		"integrations": a.integrations.Status(),
	})
}
