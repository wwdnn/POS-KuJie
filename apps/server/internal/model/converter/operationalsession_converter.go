package converter

import (
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
)

func OperationalSessionToResponse(s *entity.OperationalSession) *model.OperationalSessionResponse {
	return &model.OperationalSessionResponse{
		ID: s.ID, Status: s.Status, CashAccountID: s.CashAccountID,
		PhysicalAmountRp: s.PhysicalAmountRp, DifferenceReason: s.DifferenceReason,
		OpenedAt: s.OpenedAt, Version: s.Version,
	}
}

func OperationalSessionToSummary(s *entity.OperationalSession) model.OperationalSessionSummary {
	out := model.OperationalSessionSummary{OperationalSessionResponse: *OperationalSessionToResponse(s), ClosedAt: s.ClosedAt}
	if s.OpenedBy != nil {
		out.OpenedBy = *s.OpenedBy
	}
	if s.ClosedBy != nil {
		out.ClosedBy = *s.ClosedBy
	}
	return out
}
