package http

import (
	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type SessionReportController struct {
	UseCase *usecase.SessionReportUseCase
}

func NewSessionReportController(useCase *usecase.SessionReportUseCase) *SessionReportController {
	return &SessionReportController{UseCase: useCase}
}

// History: GET /staff/history?session_id=. Admin only; the id check runs first, as before.
func (c *SessionReportController) History(ctx *fiber.Ctx) error {
	id := ctx.Query("session_id")
	if id == "" {
		return model.NewProblem(400, "INVALID_INPUT", "Sesi wajib", "Pilih sesi untuk melihat riwayat.")
	}
	if middleware.GetStaff(ctx).Role != "admin" {
		return model.NewProblem(403, "FORBIDDEN", "Akses ditolak", "Riwayat keuangan hanya untuk admin.")
	}
	report, err := c.UseCase.History(ctx.UserContext(), id)
	if err != nil {
		return err
	}
	return Respond(ctx, 200, report)
}

// Export: POST /admin/sessions/:session_id/export (admin gate is on the route).
func (c *SessionReportController) Export(ctx *fiber.Ctx) error {
	queued, err := c.UseCase.Export(ctx.UserContext(), ctx.Params("session_id"))
	if err != nil {
		return err
	}
	return Respond(ctx, 202, queued)
}
