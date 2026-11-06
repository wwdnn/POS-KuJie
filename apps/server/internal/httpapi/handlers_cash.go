package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/store"
)

// mountCash wires cashier POS (cash), cash ledger, settings and closing.
func (a *API) mountCash(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/staff/cash-accounts", a.cashAccounts)
	mux.HandleFunc("GET /api/v1/staff/cash-movements", a.cashMovements)
	mux.HandleFunc("POST /api/v1/staff/cash-movements", a.cashMovementCreate)
	mux.HandleFunc("POST /api/v1/staff/cash-transfers", a.cashTransferCreate)
	mux.HandleFunc("POST /api/v1/staff/cash-counts", a.cashCountCreate)
	mux.HandleFunc("GET /api/v1/staff/settings", a.settingsGet)
	mux.HandleFunc("PUT /api/v1/staff/settings", a.settingsUpdate)
	mux.HandleFunc("GET /api/v1/staff/operational-sessions/{session_id}/closing-check", a.closingCheck)
	mux.HandleFunc("POST /api/v1/staff/operational-sessions/{session_id}/close", a.sessionClose)
}

func (a *API) ledger() *store.CashLedger {
	if a.cash == nil {
		a.cash = store.NewCashLedger()
	}
	return a.cash
}

func (a *API) cashAccounts(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	respond(w, r, 200, a.ledger().AccountsList())
}

func (a *API) cashMovements(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	respond(w, r, 200, a.ledger().MovementsList(r.URL.Query().Get("account_id")))
}

func (a *API) cashMovementCreate(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		AccountID string `json:"account_id"`
		Direction string `json:"direction"`
		AmountRp  int64  `json:"amount_rp"`
		Reason    string `json:"reason"`
	}
	if decode(r, &p) != nil || p.Reason == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi catatan kas.")
		return
	}
	m, err := a.ledger().RecordManualMovement(r.Context(), domain.CashMovement{
		AccountID: p.AccountID, SessionID: a.currentSessionID(r), Direction: p.Direction,
		AmountRp: p.AmountRp, Kind: map[bool]string{true: "manual_out", false: "manual_in"}[p.Direction == "out"],
		Reason: p.Reason, RecordedBy: u.ID, Role: string(u.Role), OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 201, m)
}

func (a *API) cashTransferCreate(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		TransferID string `json:"transfer_id"`
		SourceID   string `json:"source_account_id"`
		DestID     string `json:"destination_account_id"`
		AmountRp   int64  `json:"amount_rp"`
		Reason     string `json:"reason"`
	}
	if decode(r, &p) != nil || p.Reason == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi transfer.")
		return
	}
	t, err := a.ledger().RecordTransfer(r.Context(), p.TransferID, p.SourceID, p.DestID, p.AmountRp, p.Reason, u, time.Now().UTC())
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 201, t)
}

func (a *API) cashCountCreate(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		AccountID  string `json:"account_id"`
		PhysicalRp int64  `json:"physical_amount_rp"`
		Reason     string `json:"difference_reason"`
	}
	if decode(r, &p) != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi hitung fisik.")
		return
	}
	if u.Role != domain.Admin && p.AccountID != "drawer" {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin yang menghitung kas kafe.")
		return
	}
	c, err := a.ledger().RecordCount(r.Context(), p.AccountID, p.PhysicalRp, p.Reason, a.currentSessionID(r), u.ID, time.Now().UTC())
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 201, c)
}

func (a *API) settingsGet(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	respond(w, r, 200, a.ledger().SettingsSnapshot())
}

func (a *API) settingsUpdate(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	if u.Role != domain.Admin {
		problem(w, 403, "FORBIDDEN", "Akses ditolak", "Hanya admin dapat mengubah pengaturan.")
		return
	}
	var p domain.RoundingSettings
	if decode(r, &p) != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi pengaturan.")
		return
	}
	s, err := a.ledger().UpdateSettings(p)
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 200, s)
}

func (a *API) currentSessionID(r *http.Request) string {
	s, err := a.store.CurrentSession(r.Context())
	if err != nil {
		return ""
	}
	return s.ID
}

// ClosingBarrier lists what still blocks closing (FR73, FR119): active orders.
// Refund belum dibayar dan kertas belum diinput bukan penghalang otomatis di
// fase ini; kertas manual di luar sistem tidak dapat diketahui server.
func (a *API) closingCheck(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	sess, err := a.store.CurrentSession(r.Context())
	if err != nil || sess.ID != r.PathValue("session_id") {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi aktif tidak cocok.")
		return
	}
	barriers := a.customer().customers.ActiveOrders(r.Context(), sess.ID)
	respond(w, r, 200, map[string]any{
		"session_id": sess.ID,
		"status":     sess.Status,
		"can_close":  len(barriers) == 0,
		"barriers":   barriers,
	})
}

func (a *API) sessionClose(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		FinalCountID          string `json:"final_count_id"`
		DeclaredPaperComplete bool   `json:"declared_paper_entries_complete"`
	}
	if decode(r, &p) != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi closing.")
		return
	}
	sess, err := a.store.CurrentSession(r.Context())
	if err != nil || sess.ID != r.PathValue("session_id") {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi aktif tidak cocok.")
		return
	}
	barriers := a.customer().customers.ActiveOrders(r.Context(), sess.ID)
	if len(barriers) > 0 {
		respond(w, r, 409, map[string]any{"can_close": false, "barriers": barriers})
		return
	}
	if p.FinalCountID == "" {
		problem(w, 400, "INVALID_INPUT", "Hitung fisik wajib", "Closing membutuhkan hitung fisik laci (FR77).")
		return
	}
	closed, err := a.store.ApplyAction(r.Context(), u, store.Action{
		ID: "close-" + sess.ID, Type: "session.close",
		Payload:    mustJSON(map[string]any{"session_id": sess.ID, "final_count_id": p.FinalCountID, "declared_paper_entries_complete": p.DeclaredPaperComplete}),
		OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		switch {
		case errors.Is(err, store.ErrConflict):
			problem(w, 409, "CLOSING_BLOCKED", "Closing ditolak", "Masih ada penghalang closing.")
		case errors.Is(err, store.ErrNotFound):
			problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi aktif tidak cocok.")
		default:
			problem(w, 400, "INVALID_INPUT", "Closing gagal", "Periksa isi closing.")
		}
		return
	}
	respond(w, r, 200, closed)
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func (a *API) cashProblem(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		problem(w, 404, "NOT_FOUND", "Data tidak ditemukan", "Akun kas tidak tersedia.")
	case errors.Is(err, store.ErrInvalid):
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa nominal dan arah gerak kas.")
	case errors.Is(err, store.ErrSameAccount):
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Akun asal dan tujuan harus berbeda.")
	default:
		problem(w, 409, "CASH_INSUFFICIENT", "Kas tidak cukup", "Saldo akun tidak mencukupi.")
	}
}
