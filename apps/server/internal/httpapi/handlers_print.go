package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/thekujie/server/internal/application"
	"github.com/thekujie/server/internal/domain"
)

func (a *API) mountPrint(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/staff/orders/{id}/print-jobs", a.orderPrintJobs)
}

// recordPrint applies one device report. The action id is the job or attempt
// id, so a resent batch is recognised by the stored row, not by a second
// idempotency table. The actor is always the logged-in user, never the payload.
func (a *API) recordPrint(ctx context.Context, u domain.StaffUser, env syncEnvelope) error {
	if env.Type == "print.record_job" {
		var p struct {
			OrderID        string          `json:"order_id"`
			Kind           string          `json:"kind"`
			Payload        json.RawMessage `json:"payload"`
			OriginalJobID  string          `json:"original_job_id"`
			PrinterAddress string          `json:"printer_address"`
		}
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return application.ErrInvalidPrint
		}
		return a.services.Print.RecordJob(ctx, application.PrintJobCommand{ActorRole: string(u.Role), PrintJob: domain.PrintJob{
			ID: env.ActionID, OrderID: p.OrderID, Kind: p.Kind, Payload: p.Payload,
			OriginalJobID: p.OriginalJobID, PrinterAddress: p.PrinterAddress, CreatedBy: u.ID,
		}})
	}
	var p struct {
		JobID      string    `json:"job_id"`
		State      string    `json:"state"`
		Error      string    `json:"error"`
		Reason     string    `json:"reason"`
		Recipient  string    `json:"recipient"`
		OccurredAt time.Time `json:"occurred_at"`
	}
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		return application.ErrInvalidPrint
	}
	return a.services.Print.RecordAttempt(ctx, application.PrintAttemptCommand{ActorRole: string(u.Role), PrintAttempt: domain.PrintAttempt{
		ID: env.ActionID, JobID: p.JobID, State: p.State, Error: p.Error, Reason: p.Reason,
		Recipient: p.Recipient, ActorID: u.ID, OccurredAt: p.OccurredAt,
	}})
}

func (a *API) orderPrintJobs(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.auth(w, r); !ok {
		return
	}
	jobs, err := a.services.Print.ForOrder(r.Context(), r.PathValue("id"))
	if err != nil {
		a.logger.Error("print history failed", "error", err)
		problem(w, 500, "INTERNAL_ERROR", "Kesalahan server", "Riwayat cetak tidak dapat dibaca.")
		return
	}
	respond(w, r, 200, map[string]any{"items": jobs})
}
