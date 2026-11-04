package store

import (
	"github.com/thekujie/server/internal/domain"
)

type CatalogSnapshot interface {
	Menu(id string) *domain.MenuItem
	Option(menu *domain.MenuItem, optionID string) *domain.OrderOption
	Table(id string) *domain.Table
}

type NewOrderItem struct {
	ItemID    string   `json:"item_id"`
	MenuID    string   `json:"menu_id"`
	Quantity  int      `json:"quantity"`
	Notes     string   `json:"notes"`
	OptionIDs []string `json:"option_ids"`
}

type NewOrder struct {
	OrderID         string             `json:"order_id"`
	ServiceType     domain.ServiceType `json:"service_type"`
	Items           []NewOrderItem     `json:"items"`
	AcceptedTotalRp int64              `json:"accepted_total_rp"`
}
