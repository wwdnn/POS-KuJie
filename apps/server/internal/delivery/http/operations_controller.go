package http

import (
	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type OperationsController struct {
	UseCase *usecase.OperationsUseCase
}

func NewOperationsController(useCase *usecase.OperationsUseCase) *OperationsController {
	return &OperationsController{UseCase: useCase}
}

// Ready: GET /readyz (open).
func (c *OperationsController) Ready(ctx *fiber.Ctx) error {
	if err := c.UseCase.Ready(ctx.UserContext()); err != nil {
		return err
	}
	return Respond(ctx, 200, map[string]string{"status": "ready"})
}

// Status: GET /admin/operations/status (admin gate is on the route).
func (c *OperationsController) Status(ctx *fiber.Ctx) error {
	return Respond(ctx, 200, c.UseCase.Status())
}

// Backup: POST /admin/backups (admin gate is on the route).
// ponytail: on PostgreSQL the database is the backup surface (pg_dump, WAL archiving), run by the
// operator outside this process (cmd/ops backup). Wire this to a job once deployment manifests exist.
func (c *OperationsController) Backup(ctx *fiber.Ctx) error {
	return model.NewProblem(501, "BACKUP_UNSUPPORTED", "Backup tidak tersedia", "Backup basis data dijalankan di luar aplikasi.")
}
