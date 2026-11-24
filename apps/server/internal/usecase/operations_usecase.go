package usecase

import (
	"context"

	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/gateway/sheets"
	"github.com/thekujie/server/internal/gateway/telegram"
	"github.com/thekujie/server/internal/model"
	"gorm.io/gorm"
)

// OperationsUseCase answers /readyz and the admin operations status.
type OperationsUseCase struct {
	DB       *gorm.DB
	Log      *logrus.Logger
	Media    *MediaUseCase
	Sheets   *sheets.Gateway
	Telegram *telegram.Gateway
}

func NewOperationsUseCase(db *gorm.DB, log *logrus.Logger, media *MediaUseCase, s *sheets.Gateway, t *telegram.Gateway) *OperationsUseCase {
	return &OperationsUseCase{DB: db, Log: log, Media: media, Sheets: s, Telegram: t}
}

// Ready checks the critical dependencies: the database and a writable media directory.
func (c *OperationsUseCase) Ready(ctx context.Context) error {
	sqlDB, err := c.DB.DB()
	if err == nil {
		err = sqlDB.PingContext(ctx)
	}
	if err != nil {
		return model.NewProblem(503, "NOT_READY", "Layanan belum siap", "Penyimpanan tidak tersedia.")
	}
	if err := c.Media.Writable(); err != nil {
		return model.NewProblem(503, "NOT_READY", "Layanan belum siap", "Penyimpanan media tidak dapat ditulis.")
	}
	return nil
}

// Status keeps the shape of the old body: backup is the operator's pg_dump job, not this process.
func (c *OperationsUseCase) Status() map[string]any {
	exported, sheetsErr := c.Sheets.Status()
	alerts, telegramErr := c.Telegram.Status()
	errs := map[string]string{}
	if sheetsErr != "" {
		errs["sheets"] = sheetsErr
	}
	if telegramErr != "" {
		errs["telegram"] = telegramErr
	}
	return map[string]any{
		"backup":       map[string]any{"managed_externally": true},
		"integrations": map[string]any{"exported_sessions": exported, "active_alerts": alerts, "errors": errs},
	}
}
