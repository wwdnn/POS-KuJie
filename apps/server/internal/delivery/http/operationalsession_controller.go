package http

import (
	"strconv"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type OperationalSessionController struct {
	Log     *logrus.Logger
	UseCase *usecase.OperationalSessionUseCase
}

func NewOperationalSessionController(useCase *usecase.OperationalSessionUseCase, logger *logrus.Logger) *OperationalSessionController {
	return &OperationalSessionController{Log: logger, UseCase: useCase}
}

func (c *OperationalSessionController) Current(ctx *fiber.Ctx) error {
	session, err := c.UseCase.Current(ctx.UserContext())
	if err != nil {
		return err
	}
	return Respond(ctx, fiber.StatusOK, session)
}

// History lists shifts newest first. Both roles see the shift itself; who
// opened and closed it is admin only.
func (c *OperationalSessionController) History(ctx *fiber.Ctx) error {
	limit, after, err := PageParams(ctx)
	if err != nil {
		return err
	}
	rows, next, err := c.UseCase.History(ctx.UserContext(), after, limit)
	if err != nil {
		return err
	}
	if middleware.GetStaff(ctx).Role != "admin" {
		for i := range rows {
			rows[i].OpenedBy, rows[i].ClosedBy = "", ""
		}
	}
	out := map[string]any{"sessions": rows, "next_cursor": nil}
	if next != nil {
		out["next_cursor"] = SignCursor(*next)
	}
	return Respond(ctx, fiber.StatusOK, out)
}

// PageParams reads the shared keyset parameters: limit 1..100 (default 50) and
// a signed cursor. Reused by every paged list.
func PageParams(ctx *fiber.Ctx) (int, *model.Cursor, error) {
	limit := 50
	if v := ctx.Query("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 100 {
			return 0, nil, model.ProblemInvalidInput("Limit harus 1 sampai 100.")
		}
		limit = n
	}
	var after *model.Cursor
	if v := ctx.Query("cursor"); v != "" {
		cursor, ok := ParseCursor(v)
		if !ok {
			return 0, nil, model.ProblemInvalidInput("Cursor tidak valid.")
		}
		after = cursor
	}
	return limit, after, nil
}
