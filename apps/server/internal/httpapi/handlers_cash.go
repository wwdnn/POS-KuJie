package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

// mountCash wires cashier POS (cash), cash ledger, settings and closing.
func (a *API) mountCash(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/staff/cash-accounts", a.cashAccounts)
	mux.HandleFunc("GET /api/v1/staff/cash-movements", a.cashMovements)
	mux.HandleFunc("POST /api/v1/staff/cash-movements", a.cashMovementCreate)
	mux.HandleFunc("POST /api/v1/staff/cash-transfers", a.cashTransferCreate)
	mux.HandleFunc("POST /api/v1/staff/cash-counts", a.cashCountCreate)
	mux.HandleFunc("GET /api/v1/staff/cash-recap", a.cashRecap)
	mux.HandleFunc("GET /api/v1/staff/settings", a.settingsGet)
	mux.HandleFunc("PUT /api/v1/staff/settings", a.settingsUpdate)
	mux.HandleFunc("GET /api/v1/staff/operational-sessions/{session_id}/closing-check", a.closingCheck)
	mux.HandleFunc("POST /api/v1/staff/operational-sessions/{session_id}/close", a.sessionClose)
}

func (a *API) cashAccounts(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	accounts, err := a.services.Cash.Accounts(r.Context())
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 200, accounts)
}

func (a *API) cashMovements(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	limit, after, ok := pageParams(w, r)
	if !ok {
		return
	}
	movements, next, err := a.services.Cash.Movements(r.Context(), r.URL.Query().Get("account_id"), after, limit)
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	out := map[string]any{"items": movements, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = signCursor(*next)
	}
	respond(w, r, 200, out)
}

// currentSessionID answers empty when no shift is open. Cash recorded outside
// a shift still has to land in the ledger; it simply belongs to no session.
func (a *API) currentSessionID(r *http.Request) string {
	session, err := a.services.OperationalSession.Current(r.Context())
	if err != nil || session == nil {
		return ""
	}
	return session.ID
}

func (a *API) cashMovementCreate(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		MovementID string `json:"movement_id"`
		AccountID  string `json:"account_id"`
		Direction  string `json:"direction"`
		AmountRp   int64  `json:"amount_rp"`
		Reason     string `json:"reason"`
	}
	if decode(r, &p) != nil || p.Reason == "" {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi catatan kas.")
		return
	}
	if p.MovementID == "" {
		p.MovementID = randomToken()
	}
	movement, err := a.services.Cash.RecordManualMovement(r.Context(), application.ManualCashMovementCommand{
		MovementID: p.MovementID, AccountID: p.AccountID, SessionID: a.currentSessionID(r),
		Direction: p.Direction, AmountRp: p.AmountRp, Reason: p.Reason,
		ActorID: u.ID, ActorRole: string(u.Role), At: time.Now().UTC(),
	})
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 201, movement)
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
	if p.TransferID == "" {
		p.TransferID = randomToken()
	}
	transfer, err := a.services.Cash.RecordTransfer(r.Context(), application.CashTransferCommand{
		TransferID: p.TransferID, OutMovementID: p.TransferID + "-out", InMovementID: p.TransferID + "-in",
		SourceAccountID: p.SourceID, DestinationAccountID: p.DestID, SessionID: a.currentSessionID(r),
		AmountRp: p.AmountRp, Reason: p.Reason, ActorID: u.ID, ActorRole: string(u.Role), At: time.Now().UTC(),
	})
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 201, transfer)
}

func (a *API) cashCountCreate(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	var p struct {
		CountID    string `json:"count_id"`
		AccountID  string `json:"account_id"`
		PhysicalRp int64  `json:"physical_amount_rp"`
		CountType  string `json:"count_type"`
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
	if p.CountID == "" {
		p.CountID = randomToken()
	}
	if p.CountType == "" {
		p.CountType = "spot"
	}
	count, err := a.services.Cash.RecordCount(r.Context(), application.CashCountCommand{
		CountID: p.CountID, AccountID: p.AccountID, SessionID: a.currentSessionID(r),
		PhysicalRp: p.PhysicalRp, CountType: p.CountType, Reason: p.Reason,
		ActorID: u.ID, ActorRole: string(u.Role), At: time.Now().UTC(),
	})
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 201, count)
}

func (a *API) settingsGet(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	settings, err := a.services.Settings.Current(r.Context())
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Pengaturan tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, settings)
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
	settings, err := a.services.Settings.Update(r.Context(), p)
	if err != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi pengaturan.")
		return
	}
	respond(w, r, 200, settings)
}

// closingCheck lists what still blocks closing (FR73, FR119): orders whose
// money has not settled. Unpaid refunds and paper slips are not automatic
// barriers; the server cannot know about paper handled outside the system.
func (a *API) closingCheck(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	session, err := a.services.OperationalSession.Current(r.Context())
	if err != nil || session == nil || session.ID != r.PathValue("session_id") {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi aktif tidak cocok.")
		return
	}
	barriers, err := a.services.Query.UnsettledOrders(r.Context(), session.ID)
	if err != nil {
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Penghalang closing tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, map[string]any{
		"session_id": session.ID,
		"status":     session.Status,
		"can_close":  len(barriers) == 0,
		"barriers":   barriers,
	})
}

func (a *API) sessionClose(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	var p struct {
		FinalCountID          string                        `json:"final_count_id"`
		DeclaredPaperComplete bool                          `json:"declared_paper_entries_complete"`
		ReserveDecisions      []application.ReserveDecision `json:"reserve_decisions"`
	}
	if decode(r, &p) != nil {
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa isi closing.")
		return
	}
	session, err := a.services.OperationalSession.Current(r.Context())
	if err != nil || session == nil || session.ID != r.PathValue("session_id") {
		problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi aktif tidak cocok.")
		return
	}
	actor := ""
	if u, _, ok := a.auth(w, r); ok {
		actor = u.ID
	}
	decisions := p.ReserveDecisions
	for i := range decisions {
		if decisions[i].RefundID == "" {
			decisions[i].RefundID = randomToken()
		}
	}
	closed, err := a.services.OperationalSession.Close(r.Context(), session.ID, session.Version, p.FinalCountID, decisions, actor, time.Now().UTC())
	if err != nil {
		switch {
		case errors.Is(err, application.ErrClosingBlocked):
			barriers, _ := a.services.Query.UnsettledOrders(r.Context(), session.ID)
			respond(w, r, 409, map[string]any{"can_close": false, "barriers": barriers})
		case errors.Is(err, application.ErrReserveUndecided):
			reserves, _ := a.services.Query.UntakenReserves(r.Context(), session.ID)
			respond(w, r, 409, map[string]any{"can_close": false, "untaken_reserves": reserves})
		case errors.Is(err, application.ErrFinalCountRequired):
			problem(w, 400, "INVALID_INPUT", "Hitung fisik wajib", "Closing membutuhkan hitung fisik laci sesi ini (FR77).")
		case errors.Is(err, application.ErrInvalidSession):
			problem(w, 409, "CLOSING_BLOCKED", "Closing ditolak", "Masih ada penghalang closing.")
		case errors.Is(err, application.ErrNoOpenSession):
			problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi aktif tidak cocok.")
		default:
			problem(w, 400, "INVALID_INPUT", "Closing gagal", "Periksa isi closing.")
		}
		return
	}
	respond(w, r, 200, closed)
}

func (a *API) cashProblem(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrInsufficientCash):
		problem(w, 409, "CASH_INSUFFICIENT", "Kas tidak cukup", "Saldo akun tidak mencukupi.")
	case errors.Is(err, application.ErrInvalidCash):
		problem(w, 400, "INVALID_INPUT", "Data tidak valid", "Periksa nominal, arah gerak kas, dan akun.")
	default:
		problem(w, 404, "NOT_FOUND", "Data tidak ditemukan", "Akun kas tidak tersedia.")
	}
}

// cashRecap: admin reads any range (from/to) or one shift (session_id); a
// cashier only reads the open shift, so from/to from a cashier is refused.
// Dates are YYYY-MM-DD (Asia/Jakarta day; "to" inclusive) or RFC3339 ("to" exclusive).
func (a *API) cashRecap(w http.ResponseWriter, r *http.Request) {
	u, _, ok := a.auth(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	var filter application.RecapFilter
	if u.Role != domain.Admin {
		if q.Get("from") != "" || q.Get("to") != "" || (q.Get("session_id") != "" && q.Get("session_id") != a.currentSessionID(r)) {
			problem(w, 403, "FORBIDDEN", "Akses ditolak", "Kasir hanya melihat rekap sesi sendiri.")
			return
		}
		if filter.SessionID = a.currentSessionID(r); filter.SessionID == "" {
			problem(w, 404, "NOT_FOUND", "Sesi tidak ditemukan", "Tidak ada sesi kasir aktif.")
			return
		}
	} else if filter.SessionID = q.Get("session_id"); filter.SessionID == "" {
		var err1, err2 error
		filter.From, err1 = parseRecapTime(q.Get("from"), false)
		filter.To, err2 = parseRecapTime(q.Get("to"), true)
		if err1 != nil || err2 != nil {
			problem(w, 400, "INVALID_INPUT", "Data tidak valid", "from dan to wajib (YYYY-MM-DD atau RFC3339).")
			return
		}
	}
	recap, err := a.services.Cash.Recap(r.Context(), filter)
	if err != nil {
		a.cashProblem(w, err)
		return
	}
	respond(w, r, 200, recap)
}

var jakarta = time.FixedZone("WIB", 7*3600)

func parseRecapTime(v string, end bool) (time.Time, error) {
	if t, err := time.ParseInLocation("2006-01-02", v, jakarta); err == nil {
		if end {
			t = t.AddDate(0, 0, 1)
		}
		return t.UTC(), nil
	}
	t, err := time.Parse(time.RFC3339, v)
	return t.UTC(), err
}
