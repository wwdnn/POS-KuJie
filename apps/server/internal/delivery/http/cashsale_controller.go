package http

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

type saleItem struct {
	MenuID    string   `json:"menu_id"`
	Quantity  int      `json:"quantity"`
	OptionIDs []string `json:"option_ids"`
	Notes     string   `json:"notes"`
}

func saleItems(orderID string, in []saleItem) []usecase.CashSaleItem {
	out := make([]usecase.CashSaleItem, 0, len(in))
	for i, it := range in {
		out = append(out, usecase.CashSaleItem{ItemID: fmt.Sprintf("%s-%d", orderID, i+1), MenuID: it.MenuID,
			Quantity: it.Quantity, OptionIDs: it.OptionIDs, Notes: it.Notes})
	}
	return out
}

// RegisterSaleActions adds order.create_qris_sale, order.record_cash_sale and payment.record_cash.
// qrisOff is the POS_QRIS_ENABLED=false capability switch for NEW QRIS sales only.
func RegisterSaleActions(c *ActionController, sales *usecase.CashSaleUseCase, qrisOff bool) {
	reg := func(t string, f func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error)) {
		c.Register(t, usecase.ActionHandler{Cashier: true, Apply: f})
	}
	reg("order.create_qris_sale", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		if qrisOff {
			return nil, model.ErrCapabilityOff
		}
		var p struct {
			OrderID         string             `json:"order_id"`
			ServiceType     entity.ServiceType `json:"service_type"`
			CustomerLabel   *string            `json:"customer_label"`
			AcceptedTotalRp int64              `json:"accepted_total_rp"`
			Items           []saleItem         `json:"items"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		label, err := model.CustomerLabel(p.CustomerLabel, false)
		if err != nil {
			return nil, err
		}
		return result(sales.CreateQRISSale(tx, usecase.QRISSaleCommand{CustomerLabel: label, OrderID: p.OrderID,
			ServiceType: p.ServiceType, AcceptedTotalRp: p.AcceptedTotalRp, Items: saleItems(p.OrderID, p.Items), Now: time.Now().UTC()}))
	})
	reg("order.record_cash_sale", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			OrderID         string             `json:"order_id"`
			TableID         string             `json:"table_id"`
			ServiceType     entity.ServiceType `json:"service_type"`
			CustomerLabel   *string            `json:"customer_label"`
			AcceptedTotalRp int64              `json:"accepted_total_rp"`
			CashTenderedRp  int64              `json:"cash_tendered_rp"`
			PolicyRevision  int64              `json:"policy_revision"`
			Items           []saleItem         `json:"items"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		label, err := model.CustomerLabel(p.CustomerLabel, true) // outbox lama tanpa field: '' (FR122)
		if err != nil {
			return nil, err
		}
		return result(sales.RecordSale(tx, usecase.CashSaleCommand{CustomerLabel: label, OrderID: p.OrderID,
			PaymentID: in.ActionID + "-payment", MovementID: in.ActionID + "-movement", TableID: p.TableID,
			ServiceType: p.ServiceType, AcceptedTotalRp: p.AcceptedTotalRp, CashTenderedRp: p.CashTenderedRp,
			PolicyRevision: p.PolicyRevision, Items: saleItems(p.OrderID, p.Items),
			ActorID: in.Actor.ID, ActorRole: in.Actor.Role, At: time.Now().UTC()}))
	})
	reg("payment.record_cash", func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			OrderID        string `json:"order_id"`
			CashTenderedRp int64  `json:"cash_tendered_rp"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(sales.RecordPayment(tx, usecase.CashPaymentCommand{OrderID: p.OrderID,
			PaymentID: in.ActionID + "-payment", MovementID: in.ActionID + "-movement",
			CashTenderedRp: p.CashTenderedRp, ActorID: in.Actor.ID, ActorRole: in.Actor.Role, At: time.Now().UTC()}))
	})
}
