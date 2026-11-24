package http

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

// CashController: cash ledger endpoints, recap and the closing check.
type CashController struct {
	Log      *logrus.Logger
	Cash     *usecase.CashUseCase
	Sessions *usecase.OperationalSessionUseCase
	Query    *usecase.OrderQueryUseCase
}

func NewCashController(c *usecase.CashUseCase, s *usecase.OperationalSessionUseCase, q *usecase.OrderQueryUseCase, log *logrus.Logger) *CashController {
	return &CashController{Log: log, Cash: c, Sessions: s, Query: q}
}

func (c *CashController) Accounts(ctx *fiber.Ctx) error {
	accounts, err := c.Cash.Accounts(ctx.UserContext())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, accounts)
}

func (c *CashController) Movements(ctx *fiber.Ctx) error {
	limit, after, err := PageParams(ctx)
	if err != nil {
		return err
	}
	rows, next, err := c.Cash.Movements(ctx.UserContext(), ctx.Query("account_id"), after, limit)
	if err != nil {
		return err
	}
	out := map[string]any{"items": rows, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = SignCursor(*next)
	}
	return Respond(ctx, fiber.StatusOK, out)
}

func (c *CashController) CreateMovement(ctx *fiber.Ctx) error {
	req := new(model.CashMovementRequest)
	if Decode(ctx, req) != nil || req.Reason == "" {
		return model.ProblemInvalidInput("Periksa isi catatan kas.")
	}
	m, err := c.Cash.RecordManualMovement(ctx.UserContext(), *req, *middleware.GetStaff(ctx), time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusCreated, m)
}

func (c *CashController) CreateTransfer(ctx *fiber.Ctx) error {
	req := new(model.CashTransferRequest)
	if Decode(ctx, req) != nil || req.Reason == "" {
		return model.ProblemInvalidInput("Periksa isi transfer.")
	}
	t, err := c.Cash.RecordTransfer(ctx.UserContext(), *req, *middleware.GetStaff(ctx), time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusCreated, t)
}

func (c *CashController) CreateCount(ctx *fiber.Ctx) error {
	req := new(model.CashCountRequest)
	if Decode(ctx, req) != nil {
		return model.ProblemInvalidInput("Periksa isi hitung fisik.")
	}
	actor := middleware.GetStaff(ctx)
	if actor.Role != "admin" && req.AccountID != "drawer" {
		return model.NewProblem(fiber.StatusForbidden, "FORBIDDEN", "Akses ditolak", "Hanya admin yang menghitung kas kafe.")
	}
	n, err := c.Cash.RecordCount(ctx.UserContext(), *req, *actor, time.Now().UTC())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusCreated, n)
}

// Recap: admin reads any range (from/to) or one shift (session_id); a cashier only reads
// the open shift. Dates are YYYY-MM-DD (Asia/Jakarta day, "to" inclusive) or RFC3339 ("to" exclusive).
func (c *CashController) Recap(ctx *fiber.Ctx) error {
	actor := middleware.GetStaff(ctx)
	var f model.RecapFilter
	current := c.Cash.CurrentSessionID(ctx.UserContext())
	if actor.Role != "admin" {
		if ctx.Query("from") != "" || ctx.Query("to") != "" || (ctx.Query("session_id") != "" && ctx.Query("session_id") != current) {
			return model.NewProblem(fiber.StatusForbidden, "FORBIDDEN", "Akses ditolak", "Kasir hanya melihat rekap sesi sendiri.")
		}
		if f.SessionID = current; f.SessionID == "" {
			return model.NewProblem(fiber.StatusNotFound, "NOT_FOUND", "Sesi tidak ditemukan", "Tidak ada sesi kasir aktif.")
		}
	} else if f.SessionID = ctx.Query("session_id"); f.SessionID == "" {
		var err1, err2 error
		f.From, err1 = parseRecapTime(ctx.Query("from"), false)
		f.To, err2 = parseRecapTime(ctx.Query("to"), true)
		if err1 != nil || err2 != nil {
			return model.ProblemInvalidInput("from dan to wajib (YYYY-MM-DD atau RFC3339).")
		}
	}
	recap, err := c.Cash.Recap(ctx.UserContext(), f)
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, recap)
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

// ClosingCheck lists what still blocks closing (FR73, FR119): orders whose money has not
// settled. Unpaid refunds and paper slips are not automatic barriers.
func (c *CashController) ClosingCheck(ctx *fiber.Ctx) error {
	session, err := c.Sessions.Current(ctx.UserContext())
	if err != nil || session.ID == "" || session.ID != ctx.Params("session_id") {
		return model.NewProblem(fiber.StatusNotFound, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi aktif tidak cocok.")
	}
	barriers, err := c.Query.Unsettled(ctx.UserContext(), session.ID)
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, map[string]any{
		"session_id": session.ID, "status": session.Status, "can_close": len(barriers) == 0, "barriers": barriers,
	})
}

// Close is the REST twin of session.close; same error table as the old API.
func (c *CashController) Close(ctx *fiber.Ctx) error {
	var p struct {
		FinalCountID          string                    `json:"final_count_id"`
		DeclaredPaperComplete bool                      `json:"declared_paper_entries_complete"`
		ReserveDecisions      []usecase.ReserveDecision `json:"reserve_decisions"`
	}
	if Decode(ctx, &p) != nil {
		return model.ProblemInvalidInput("Periksa isi closing.")
	}
	notFound := model.NewProblem(fiber.StatusNotFound, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi aktif tidak cocok.")
	session, err := c.Sessions.Current(ctx.UserContext())
	if err != nil || session.ID == "" || session.ID != ctx.Params("session_id") {
		return notFound
	}
	for i := range p.ReserveDecisions {
		if p.ReserveDecisions[i].RefundID == "" {
			p.ReserveDecisions[i].RefundID = randomToken()
		}
	}
	closed, err := c.Sessions.CloseInTx(ctx.UserContext(), session.ID, session.Version, p.FinalCountID, p.ReserveDecisions, middleware.GetStaff(ctx).ID, time.Now().UTC())
	switch {
	case err == nil:
		return Respond(ctx, fiber.StatusOK, closed)
	case errors.Is(err, model.ErrClosingBlocked):
		barriers, _ := c.Query.Unsettled(ctx.UserContext(), session.ID)
		return Respond(ctx, fiber.StatusConflict, map[string]any{"can_close": false, "barriers": barriers})
	case errors.Is(err, model.ErrReserveUndecided):
		reserves, _ := c.Query.UntakenReserves(ctx.UserContext(), session.ID)
		return Respond(ctx, fiber.StatusConflict, map[string]any{"can_close": false, "untaken_reserves": reserves})
	case errors.Is(err, model.ErrFinalCountRequired):
		return model.NewProblem(fiber.StatusBadRequest, "INVALID_INPUT", "Hitung fisik wajib", "Closing membutuhkan hitung fisik laci sesi ini (FR77).")
	case errors.Is(err, model.ErrInvalidSession):
		return model.NewProblem(fiber.StatusConflict, "CLOSING_BLOCKED", "Closing ditolak", "Masih ada penghalang closing.")
	case errors.Is(err, model.ErrNoOpenSession):
		return notFound
	}
	return model.NewProblem(fiber.StatusBadRequest, "INVALID_INPUT", "Closing gagal", "Periksa isi closing.")
}

// RegisterCashActions adds cash.create_account (admin only).
func RegisterCashActions(c *ActionController, cash *usecase.CashUseCase) {
	c.Register("cash.create_account", usecase.ActionHandler{Cashier: false, Apply: func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p model.CreateAccountRequest
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(cash.CreateAccount(tx, p, in.Actor, time.Now().UTC()))
	}})
	// Offline-only in the old API (sync push); needs an open shift.
	c.Register("cash.record_movement", usecase.ActionHandler{Cashier: true, Apply: func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			model.CashMovementRequest
			OccurredAt time.Time `json:"occurred_at"`
		}
		if err := json.Unmarshal(in.Payload, &p); err != nil {
			return nil, err
		}
		session, err := cash.Sessions.OperationalSessionRepository.FindOpen(tx)
		if err != nil {
			return nil, err
		}
		if session == nil {
			return nil, model.ErrNoOpenSession
		}
		p.MovementID = in.ActionID
		return result(cash.SaveManualMovement(tx, p.CashMovementRequest, session.ID, in.Actor, p.OccurredAt))
	}})
}
