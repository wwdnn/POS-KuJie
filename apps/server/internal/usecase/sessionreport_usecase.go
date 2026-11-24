package usecase

import (
	"context"
	"encoding/json"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// SessionReportUseCase builds the shift report once, for both the history screen and the export,
// so what an admin reads on screen is exactly what leaves the building.
type SessionReportUseCase struct {
	DB       *gorm.DB
	Log      *logrus.Logger
	Validate *validator.Validate
	Repo     *repository.SessionReportRepository
	Cash     *repository.CashRepository
}

func NewSessionReportUseCase(db *gorm.DB, log *logrus.Logger, validate *validator.Validate, repo *repository.SessionReportRepository, cash *repository.CashRepository) *SessionReportUseCase {
	return &SessionReportUseCase{DB: db, Log: log, Validate: validate, Repo: repo, Cash: cash}
}

func (c *SessionReportUseCase) report(tx *gorm.DB, id string) (session *entity.OperationalSession, out map[string]any, err error) {
	if session, err = c.Repo.Session(tx, id); err != nil {
		return nil, nil, err
	}
	pays, err := c.Repo.Payments(tx, id)
	if err != nil {
		return nil, nil, err
	}
	refs, err := c.Repo.Refunds(tx, id)
	if err != nil {
		return nil, nil, err
	}
	moves, err := c.Cash.MovementsForSession(tx, id)
	if err != nil {
		return nil, nil, err
	}
	payments := make([]domain.Payment, 0, len(pays))
	for _, p := range pays {
		payments = append(payments, converter.SessionPaymentToDomain(p))
	}
	refunds := make([]domain.Refund, 0, len(refs))
	for _, r := range refs {
		refunds = append(refunds, converter.SessionRefundToDomain(r))
	}
	// map keeps the key order of the old body (sorted keys).
	return session, map[string]any{"session": converter.OperationalSessionToResponse(session), "payments": payments, "refunds": refunds, "cash_movements": moves}, nil
}

// History is the admin-only shift report. Every failure reads as 404, as before.
func (c *SessionReportUseCase) History(ctx context.Context, sessionID string) (map[string]any, error) {
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	_, out, err := c.report(tx, sessionID)
	if err != nil {
		return nil, model.NewProblem(404, "NOT_FOUND", "Sesi tidak ditemukan", "Riwayat sesi tidak tersedia.")
	}
	return out, nil
}

// Export queues the closed shift report for Sheets. Queued, not sent: Sheets being down never fails this
// request or touches the closed session. The job id is the session id, so asking twice queues once.
func (c *SessionReportUseCase) Export(ctx context.Context, sessionID string) (*model.ExportQueued, error) {
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	session, out, err := c.report(tx, sessionID)
	if err != nil {
		return nil, model.NewProblem(404, "NOT_FOUND", "Sesi tidak ditemukan", "Sesi tidak tersedia.")
	}
	if session.Status != string(domain.Closed) {
		return nil, model.NewProblem(409, "SESSION_NOT_CLOSED", "Sesi belum ditutup", "Ekspor hanya setelah closing final.")
	}
	payload, err := json.Marshal(map[string]any{"session_id": sessionID, "report": out})
	if err == nil {
		err = c.Repo.EnqueueExport(tx, &entity.OutboxJob{ID: "export:" + sessionID, Kind: model.ExportJobKind, Payload: payload})
	}
	if err == nil {
		err = tx.Commit().Error
	}
	if err != nil {
		c.Log.WithError(err).Error("export enqueue failed")
		return nil, model.ProblemInternal("Kesalahan server", "Ekspor belum bisa diantre. Coba lagi.")
	}
	return &model.ExportQueued{SessionID: sessionID, Queued: true}, nil
}
