package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/sirupsen/logrus"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/repository"
	"gorm.io/gorm"
)

// ActionInput is what a registered action handler receives.
type ActionInput struct {
	ActionID string // idempotency id; payment/movement ids derive from it
	Actor    model.Auth
	Payload  json.RawMessage
	Base     string // public origin for table QR links
}

// ActionHandler is one action type. Apply runs inside the ledger transaction and returns
// the JSON the client sees; the same bytes (redacted) are stored for replays.
// Cashier: true lets a cashier send it; false = admin only.
type ActionHandler struct {
	Cashier bool
	Apply   func(tx *gorm.DB, in ActionInput) (json.RawMessage, error)
}

// ActionUseCase runs every staff action through one idempotent envelope: a tablet that
// resends after a dropped reply gets the first answer back instead of applying it twice.
type ActionUseCase struct {
	DB               *gorm.DB
	Log              *logrus.Logger
	Validate         *validator.Validate
	ActionRepository *repository.ActionRepository
}

func NewActionUseCase(db *gorm.DB, logger *logrus.Logger, validate *validator.Validate, r *repository.ActionRepository) *ActionUseCase {
	return &ActionUseCase{DB: db, Log: logger, Validate: validate, ActionRepository: r}
}

func (c *ActionUseCase) Execute(ctx context.Context, actor model.Auth, req *model.ActionRequest, h ActionHandler, base string) (json.RawMessage, error) {
	out, _, err := c.Run(ctx, actor, req, h, base)
	if err != nil {
		return nil, c.mapErr(err, req.Type)
	}
	return out, nil
}

// Run is Execute without error mapping: offline sync needs the raw sentinel to pick its outcome
// (duplicate / conflict / rejected) and whether the action id was already stored (replayed).
func (c *ActionUseCase) Run(ctx context.Context, actor model.Auth, req *model.ActionRequest, h ActionHandler, base string) (_ json.RawMessage, replayed bool, _ error) {
	cmd := model.ActionCommand{
		ScopeType: "staff", ScopeID: actor.ID, ActionID: req.ID, Type: req.Type,
		ActorID: actor.ID, ActorRole: actor.Role, Request: req.Payload,
		EntityType: entityTypeOf(req.Type), EntityID: req.ID, Redact: redactorFor(req.Type),
	}
	hash, canonical, err := canonicalJSONHash(cmd.Request)
	if err != nil {
		return nil, false, model.ErrInvalidAction
	}
	var response json.RawMessage
	tx := c.DB.WithContext(ctx).Begin()
	defer tx.Rollback()
	err = func() error {
		if err := c.ActionRepository.LockPublication(tx); err != nil {
			return err
		}
		stored, err := c.ActionRepository.Find(tx, cmd.ScopeType, cmd.ScopeID, cmd.ActionID)
		if err != nil {
			return err
		}
		if stored != nil {
			if stored.RequestHash != hash {
				return model.ErrActionIDReused
			}
			response, replayed = stored.Response, true
			return nil
		}
		out, err := h.Apply(tx, ActionInput{ActionID: req.ID, Actor: actor, Payload: req.Payload, Base: base})
		if err != nil {
			return err
		}
		if !json.Valid(out) {
			return model.ErrInvalidAction
		}
		persisted, auditRequest := out, json.RawMessage(canonical)
		if cmd.Redact != nil {
			persisted, auditRequest = cmd.Redact(out), cmd.Redact(auditRequest)
		}
		position, err := c.ActionRepository.SaveChange(tx, cmd.EntityType, cmd.EntityID, cmd.Type, persisted)
		if err != nil {
			return err
		}
		meta, _ := json.Marshal(map[string]any{"request": auditRequest, "change_position": position})
		if err := c.ActionRepository.SaveAudit(tx, cmd.ActorID, cmd.ActorRole, cmd.Type, cmd.EntityType, cmd.EntityID, meta); err != nil {
			return err
		}
		if err := c.ActionRepository.Save(tx, cmd, hash, persisted, position); err != nil {
			return err
		}
		response = out
		return nil
	}()
	if err == nil {
		err = tx.Commit().Error
	}
	if err != nil {
		return nil, false, err
	}
	return response, replayed, nil
}

func (c *ActionUseCase) mapErr(err error, actionType string) error {
	var p *model.Problem
	switch {
	case errors.As(err, &p):
		return p
	case model.ProblemFromPayment(err) != nil:
		return model.ProblemFromPayment(err)
	case model.ProblemFromWork(err) != nil:
		return model.ProblemFromWork(err)
	case model.ProblemFromPrint(err) != nil:
		return model.ProblemFromPrint(err)
	case model.ProblemFromQuarantine(err) != nil:
		return model.ProblemFromQuarantine(err)
	case model.ProblemFromCash(err) != nil:
		return model.ProblemFromCash(err)
	case model.ProblemFromSession(err) != nil:
		return model.ProblemFromSession(err)
	case errors.Is(err, model.ErrActionIDReused):
		return model.ProblemIdempotencyReused()
	case errors.Is(err, model.ErrVersionConflict):
		return model.ProblemVersionConflict()
	case errors.Is(err, model.ErrInvalidAction), errors.Is(err, model.ErrInvalidCatalog), errors.Is(err, repository.ErrInvalidReference):
		return model.ProblemInvalidAction()
	}
	c.Log.WithError(err).WithField("type", actionType).Error("staff action failed")
	return model.ProblemInternal("Kesalahan server", "Aksi tidak dapat diproses.")
}

func canonicalJSONHash(raw json.RawMessage) (string, []byte, error) {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return "", nil, err
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), canonical, nil
}

// redactorFor drops table QR secrets ("code", "qr_url") from what is stored for replay,
// change_log and audit; the live reply to the admin still carries them.
func redactorFor(actionType string) func(json.RawMessage) json.RawMessage {
	if !strings.HasPrefix(actionType, "table.") {
		return nil
	}
	return func(raw json.RawMessage) json.RawMessage {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			return raw
		}
		delete(m, "code")
		delete(m, "qr_url")
		out, err := json.Marshal(m)
		if err != nil {
			return raw
		}
		return out
	}
}

func entityTypeOf(actionType string) string {
	if i := strings.Index(actionType, "."); i > 0 {
		return actionType[:i]
	}
	return "staff"
}

// decodeAction parses an action payload; a bad payload is the 400 of the action envelope.
func decodeAction(payload json.RawMessage, v any) error {
	if err := json.Unmarshal(payload, v); err != nil {
		return model.ErrInvalidAction
	}
	return nil
}

func marshalResult[T any](value T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

// Tx is the ledger transaction handed to action handlers; delivery never imports gorm.
type Tx = *gorm.DB
