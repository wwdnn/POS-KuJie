package converter

import (
	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
)

// OrdersToDomain builds the order bodies the API serves from rows loaded in bulk:
// orders, every line of all of them, and every option of all lines.
func OrdersToDomain(orders []entity.Order, items []entity.OrderItem, options []entity.OrderItemOptionRow) []*entity.OrderView {
	out := make([]*entity.OrderView, 0, len(orders))
	byID := make(map[string]*entity.OrderView, len(orders))
	for i := range orders {
		o := OrderToDomain(&orders[i])
		out = append(out, o)
		byID[o.ID] = o
	}
	slot := map[string][2]int{} // item id -> order index, item index
	index := make(map[string]int, len(out))
	for i, o := range out {
		index[o.ID] = i
	}
	for _, it := range items {
		o := byID[it.OrderID]
		if o == nil {
			continue
		}
		menuID := ""
		if it.MenuID != nil {
			menuID = *it.MenuID
		}
		o.Items = append(o.Items, entity.OrderItemView{ItemID: it.ID, MenuID: menuID, Name: it.MenuNameSnapshot, WorkGroupID: it.WorkGroupID,
			Quantity: it.Quantity, Notes: it.Notes, UnitPriceRp: it.UnitPriceRp, LineTotalRp: it.TotalRp, Options: []entity.OrderOption{}})
		slot[it.ID] = [2]int{index[it.OrderID], len(o.Items) - 1}
	}
	for _, op := range options {
		if at, ok := slot[op.OrderItemID]; ok {
			item := &out[at[0]].Items[at[1]]
			item.Options = append(item.Options, entity.OrderOption{GroupID: op.GroupID, GroupName: op.GroupNameSnapshot, OptionID: op.OptionID, Name: op.OptionNameSnapshot, PriceRp: op.PriceDeltaRp})
		}
	}
	return out
}

func OrderToDomain(e *entity.Order) *entity.OrderView {
	o := &entity.OrderView{
		ID: e.ID, Code: e.Code, ServiceType: entity.ServiceType(e.ServiceType), Status: entity.OrderStatus(e.OrderStatus),
		Payment: entity.PaymentStatus(e.PaymentStatus), TakeawayFeeRp: e.TakeawayFeeRp, TotalRp: e.TotalRp, PaidRp: e.PaidRp,
		RemainingDueRp: e.RemainingDueRp, Version: e.Version, Source: e.Source, CreatedAt: e.CreatedAt,
		CancelReason: e.CancelReason, CustomerLabel: e.CustomerLabel, SubmissionHash: e.SubmissionHash,
	}
	if e.OperationalSessionID != nil {
		o.OperationalSessionID = *e.OperationalSessionID
	}
	if e.CustomerSessionID != nil {
		o.CustomerSessionID = *e.CustomerSessionID
	}
	o.CustomerLabelMissing = o.Source == "counter" && o.CustomerLabel == ""
	if e.TableID != nil {
		o.Table = &entity.Table{ID: *e.TableID, Name: e.TableNameSnapshot}
	}
	if e.QueueNumber != nil {
		o.QueueNumber = *e.QueueNumber
	}
	if e.AccessUntil != nil {
		o.AccessUntil = *e.AccessUntil
	}
	if e.CheckoutStartedAt != nil && e.CheckoutDeadlineAt != nil {
		o.Checkout = entity.Checkout{Activated: true, StartedAt: *e.CheckoutStartedAt, DeadlineAt: *e.CheckoutDeadlineAt}
	}
	if e.RoundingRevision > 0 {
		o.CashRounding = &entity.RoundInfo{Mode: e.RoundingMode, MultipleRp: e.RoundingMultipleRp, BeforeRp: e.RoundingBeforeRp,
			DeltaRp: e.RoundingDeltaRp, AfterRp: e.TotalRp, Revision: e.RoundingRevision}
	}
	return o
}

func RemovedItemsToModel(rows []entity.RemovedItem) []model.RemovedItem {
	out := make([]model.RemovedItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.RemovedItem{ID: r.ItemID, NameSnapshot: r.MenuNameSnapshot, Quantity: r.Quantity})
	}
	return out
}

func ProgressToDomain(rows []entity.WorkRequirement) []entity.WorkProgress {
	out := make([]entity.WorkProgress, 0, len(rows))
	for _, r := range rows {
		out = append(out, entity.WorkProgress{OrderID: r.OrderID, GroupID: r.WorkGroupID, ProducedQty: r.CompletedQuantity,
			DeliveredQty: r.DeliveredQuantity, RequiredQty: r.RequiredQuantity, Version: r.Version})
	}
	return out
}

func PaymentsToDomain(rows []entity.Payment) []entity.PaymentView {
	out := make([]entity.PaymentView, 0, len(rows))
	for _, p := range rows {
		d := entity.PaymentView{ID: p.ID, OrderID: p.OrderID, Method: p.Method, AmountRp: p.AmountRp, CashTenderedRp: p.CashTenderedRp,
			CashChangeRp: p.CashChangeRp, ReceivingAccountKey: p.ReceivingAccountKey, ReceivedAt: p.CreatedAt, VerifiedAt: p.CreatedAt}
		if p.ProviderReference != nil {
			d.ProviderReference = *p.ProviderReference
		}
		if p.ClaimedAt != nil {
			d.ReceivedAt = *p.ClaimedAt
		}
		if p.VerifiedBy != nil {
			d.VerifiedByID = *p.VerifiedBy
		}
		if p.VerifiedAt != nil {
			d.VerifiedAt = *p.VerifiedAt
		}
		out = append(out, d)
	}
	return out
}

func TransactionsToModel(rows []entity.TransactionRow) []model.TransactionRow {
	out := make([]model.TransactionRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.TransactionRow(r))
	}
	return out
}
