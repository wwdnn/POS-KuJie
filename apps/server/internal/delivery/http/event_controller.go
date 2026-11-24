package http

import (
	"bufio"
	"context"
	"fmt"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

// SSEPoll and SSEHeartbeat are vars only so tests can shorten them.
// ponytail: tablets poll the change feed on this tick instead of being pushed to. Swap for LISTEN/NOTIFY when the poll cost shows up.
var (
	SSEPoll      = 3 * time.Second
	SSEHeartbeat = 15 * time.Second
)

type EventController struct {
	Sync *usecase.SyncUseCase
}

func NewEventController(sync *usecase.SyncUseCase) *EventController {
	return &EventController{Sync: sync}
}

// Stream: GET /staff/events. A signal only; clients pull /sync/changes. No id: line, same as the old API:
// a reconnect gets a fresh "ready" cursor and pulls from its own stored cursor.
// The stream writer runs after this handler returns, so nothing of fiber.Ctx may be touched inside it.
// A closed client shows up as a failed flush, which ends the loop (at the latest on the next heartbeat).
func (c *EventController) Stream(ctx *fiber.Ctx) error {
	base := ctx.UserContext()
	page, err := c.Sync.Since(base, "", 1)
	if err != nil {
		return model.ProblemInternal("Kesalahan server", "Umpan perubahan tidak dapat dibaca.")
	}
	ctx.Set(fiber.HeaderContentType, "text/event-stream")
	ctx.Set(fiber.HeaderCacheControl, "no-cache")
	ctx.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		run, cancel := context.WithCancel(base)
		defer cancel()
		send := func(format string, args ...any) bool {
			fmt.Fprintf(w, format, args...)
			return w.Flush() == nil // flush per event; error = client gone
		}
		cursor := page.Cursor
		if !send("event: ready\ndata: {\"epoch\":%q,\"cursor\":%q}\n\n", page.Epoch, cursor) {
			return
		}
		poll, beat := time.NewTicker(SSEPoll), time.NewTicker(SSEHeartbeat)
		defer poll.Stop()
		defer beat.Stop()
		for {
			select {
			case <-run.Done():
				return
			case <-beat.C:
				if !send(": ping\n\n") {
					return
				}
			case <-poll.C:
				next, err := c.Sync.Since(run, cursor, 1)
				if err != nil || len(next.Changes) == 0 {
					continue
				}
				cursor = next.Cursor
				if !send("event: changes_available\ndata: {\"cursor\":%q}\n\n", cursor) {
					return
				}
			}
		}
	})
	return nil
}
