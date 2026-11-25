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

func (c *OperationsController) Ready(ctx *fiber.Ctx) error {
	if err := c.UseCase.Ready(ctx.UserContext()); err != nil {
		return err
	}

	return Respond(ctx, 200, map[string]string{"status": "ready"})
}

func (c *OperationsController) Status(ctx *fiber.Ctx) error {
	return Respond(ctx, 200, c.UseCase.Status())
}

// ponytail: backup is pg_dump/WAL run by the operator (cmd/ops backup); wire to a job later.
func (c *OperationsController) Backup(ctx *fiber.Ctx) error {
	return model.NewProblem(501, "BACKUP_UNSUPPORTED", "Backup tidak tersedia", "Backup basis data dijalankan di luar aplikasi.")
}
