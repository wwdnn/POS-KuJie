package converter

import (
	"github.com/thekujie/server/internal/domain"
	"github.com/thekujie/server/internal/entity"
)

func SessionPaymentToDomain(p entity.SessionPaymentRow) domain.Payment {
	return domain.Payment{ID: p.ID, OrderID: p.OrderID, Method: p.Method, AmountRp: p.AmountRp,
		CashTenderedRp: p.CashTenderedRp, CashChangeRp: p.CashChangeRp, ProviderReference: p.ProviderReference,
		ReceivingAccountKey: p.ReceivingAccountKey, ReceivedAt: p.ReceivedAt, VerifiedByID: p.VerifiedBy, VerifiedAt: p.VerifiedAt}
}

func SessionRefundToDomain(r entity.SessionRefundRow) domain.Refund {
	out := domain.Refund{ID: r.ID, OrderID: r.OrderID, AmountRp: r.AmountRp, Reason: r.Reason, Status: r.Status,
		CreatedBy: r.CreatedBy, DoneBy: r.DoneBy, DoneMethod: r.DoneMethod, DoneRef: r.DoneRef}
	if r.DoneAt != nil {
		out.DoneAt, out.MarkedDone = *r.DoneAt, true
	}
	return out
}
