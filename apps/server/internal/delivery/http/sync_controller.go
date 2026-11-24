package http

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/delivery/http/middleware"
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type SyncController struct {
	Sync       *usecase.SyncUseCase
	Actions    *ActionController
	Quarantine *usecase.QuarantineUseCase
	PrintOff   bool
}

func NewSyncController(sync *usecase.SyncUseCase, actions *ActionController, quarantine *usecase.QuarantineUseCase, printOff bool) *SyncController {
	return &SyncController{Sync: sync, Actions: actions, Quarantine: quarantine, PrintOff: printOff}
}

func (c *SyncController) Changes(ctx *fiber.Ctx) error {
	limit, _ := strconv.Atoi(ctx.Query("limit"))
	page, err := c.Sync.Since(ctx.UserContext(), ctx.Query("cursor"), limit)
	if err != nil {
		// The old API answered 409 CURSOR_EXPIRED for every failure; Android's SyncEngine keys on that code.
		return model.NewProblem(409, "CURSOR_EXPIRED", "Cursor tidak berlaku", "Epoch berubah; lakukan bootstrap ulang.")
	}
	return Respond(ctx, 200, map[string]any{"epoch": page.Epoch, "changes": page.Changes, "next_cursor": page.Cursor, "has_more": page.HasMore})
}

func (c *SyncController) Push(ctx *fiber.Ctx) error {
	var batch struct {
		Actions []model.SyncEnvelope `json:"actions"`
	}
	if Decode(ctx, &batch) != nil || len(batch.Actions) == 0 {
		return model.ProblemInvalidInput("Batch kosong atau format salah.")
	}
	if len(batch.Actions) > model.MaxPushBatch {
		return model.NewProblem(413, "BATCH_TOO_LARGE", "Batch terlalu besar", fmt.Sprintf("Maksimal %d aksi per batch.", model.MaxPushBatch))
	}
	actor := *middleware.GetStaff(ctx)
	allow, done := usecase.SyncPushTypes(), map[string]bool{}
	out := make([]model.SyncOutcome, 0, len(batch.Actions))
	for _, env := range batch.Actions {
		result := c.apply(ctx, actor, env, allow, done)
		out = append(out, result)
		if result.Outcome == "accepted" || result.Outcome == "duplicate" {
			done[env.ActionID] = true
		}
	}
	return Respond(ctx, 200, map[string]any{"results": out})
}

func (c *SyncController) apply(ctx *fiber.Ctx, actor model.Auth, env model.SyncEnvelope, allow, done map[string]bool) model.SyncOutcome {
	for _, dep := range env.DependsOn {
		if !done[dep] {
			return model.SyncOutcome{ActionID: env.ActionID, Outcome: "blocked_dependency"}
		}
	}
	if env.ActionID == "" || env.Type == "" || len(env.Payload) == 0 || env.OccurredAt.IsZero() {
		return rejected(env.ActionID, "INVALID_INPUT")
	}
	now := time.Now().UTC()
	if env.OccurredAt.After(now.Add(usecase.MaxClockSkew)) {
		err := c.Sync.DB.WithContext(ctx.UserContext()).Transaction(func(tx usecase.Tx) error {
			return c.Quarantine.Archive(tx, domain.QuarantinedAction{ActionID: env.ActionID, ActionType: env.Type, ActorID: actor.ID,
				OccurredAt: env.OccurredAt.UTC(), ReceivedAt: now, Payload: env.Payload, Reason: "CLOCK_AHEAD"})
		})
		if err != nil {
			return model.SyncOutcome{ActionID: env.ActionID, Outcome: "rejected", Code: "INTERNAL_ERROR"}
		}
		return model.SyncOutcome{ActionID: env.ActionID, Outcome: "quarantined", DurablyArchived: true, Code: "CLOCK_AHEAD"}
	}
	if !allow[env.Type] {
		return rejected(env.ActionID, "ACTION_NOT_OFFLINE")
	}
	if c.PrintOff && (env.Type == "print.record_job" || env.Type == "print.record_attempt") {
		return rejected(env.ActionID, "CAPABILITY_OFF")
	}
	h, ok := c.Actions.handlers[env.Type]
	if !ok || !h.Cashier {
		return rejected(env.ActionID, "INVALID_INPUT")
	}
	_, replayed, err := c.Actions.UseCase.Run(ctx.UserContext(), actor, &model.ActionRequest{ID: env.ActionID, Type: env.Type, Payload: env.Payload, OccurredAt: env.OccurredAt}, h, c.Actions.Base(ctx))
	if err == nil && replayed {
		err = model.ErrActionIDReused // same outcome as the old API: a resent action is a duplicate
	}
	return syncOutcome(env.ActionID, err)
}

func rejected(id, code string) model.SyncOutcome {
	return model.SyncOutcome{ActionID: id, Outcome: "rejected", DurablyArchived: true, Code: code}
}

// syncOutcome decides whether the phone should retry: conflict = device is behind, refresh;
// rejected = final. Same table as the old API.
func syncOutcome(id string, err error) model.SyncOutcome {
	switch {
	case err == nil:
		return model.SyncOutcome{ActionID: id, Outcome: "accepted", BusinessApplied: true, DurablyArchived: true}
	case errors.Is(err, model.ErrDuplicateCashSale), errors.Is(err, model.ErrActionIDReused), errors.Is(err, model.ErrDuplicatePrint):
		return model.SyncOutcome{ActionID: id, Outcome: "duplicate", BusinessApplied: true, DurablyArchived: true}
	case errors.Is(err, model.ErrPaperNumberUsed):
		return model.SyncOutcome{ActionID: id, Outcome: "conflict", DurablyArchived: true, Code: "PAPER_NUMBER_USED"}
	case errors.Is(err, model.ErrFulfillmentConflict), errors.Is(err, model.ErrNotQueued), errors.Is(err, model.ErrOrderingClosed),
		errors.Is(err, model.ErrNoOpenSession), errors.Is(err, model.ErrVersionConflict), errors.Is(err, model.ErrPrintFinal):
		return model.SyncOutcome{ActionID: id, Outcome: "conflict", DurablyArchived: true, Code: "VERSION_CONFLICT"}
	case errors.Is(err, model.ErrInvalidCustomerLabel):
		return rejected(id, "INVALID_CUSTOMER_LABEL")
	}
	return rejected(id, "INVALID_INPUT")
}
