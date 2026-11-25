package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/model/converter"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// Outlives a visit but not a day, so a left-behind phone cannot order on the next table.
const CustomerSessionDuration = 6 * time.Hour

type CustomerSessionUseCase struct {
	DB                        *gorm.DB
	Log                       *logrus.Logger
	Validate                  *validator.Validate
	CustomerSessionRepository *repository.CustomerSessionRepository
}

func NewCustomerSessionUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate,
	customerSessionRepository *repository.CustomerSessionRepository) *CustomerSessionUseCase {
	return &CustomerSessionUseCase{DB: db, Log: logger, Validate: validate, CustomerSessionRepository: customerSessionRepository}
}

func (c *CustomerSessionUseCase) Create(ctx context.Context, request *model.CreateCustomerSessionRequest) (*model.CustomerSessionResponse, error) {
	reserve := request.Entry == "reserve"
	if (request.Entry != "" && !reserve) || reserve == (request.TableID != "") {
		return nil, model.ProblemInvalidInput("Isi permintaan tidak sah.")
	}
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()

	if !reserve {
		exists, err := c.CustomerSessionRepository.TableExists(tx, request.TableID)
		if err != nil {
			c.Log.WithError(err).Error("error checking table")
			return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibuat.")
		}
		if !exists {
			return nil, model.ProblemTableNotFound()
		}
	}
	token := randomToken()
	at := request.At.UTC()
	session := &entity.CustomerSession{
		ID: randomToken(), TokenHash: HashToken(token), CreatedAt: at, ExpiresAt: at.Add(CustomerSessionDuration),
	}

	if !reserve {
		session.TableID = &request.TableID
	}
	if err := c.CustomerSessionRepository.Create(tx, session); err != nil {
		c.Log.WithError(err).Error("error creating customer session")
		return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibuat.")
	}
	if err := tx.Commit().Error; err != nil {
		c.Log.WithError(err).Error("error committing customer session")
		return nil, model.ProblemInternal("Kesalahan server", "Sesi tidak dapat dibuat.")
	}
	response := converter.CustomerSessionToResponse(session)
	response.Token, response.CSRFToken = token, CSRFTokenFor(token)
	return response, nil
}

func (c *CustomerSessionUseCase) ByToken(ctx context.Context, token string) (*model.CustomerSessionResponse, error) {
	if token == "" {
		return nil, model.ProblemUnauthorized("Sesi pelanggan tidak tersedia.")
	}
	var session entity.CustomerSession
	err := c.CustomerSessionRepository.FindLiveByTokenHash(c.DB.WithContext(ctx), &session, HashToken(token), time.Now().UTC())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, model.ProblemUnauthorized("Sesi pelanggan tidak valid.")
	}
	if err != nil {
		c.Log.WithError(err).Error("error finding customer session")
		return nil, model.ProblemUnauthorized("Sesi pelanggan tidak valid.")
	}
	response := converter.CustomerSessionToResponse(&session)
	response.CSRFToken = CSRFTokenFor(token)
	return response, nil
}
