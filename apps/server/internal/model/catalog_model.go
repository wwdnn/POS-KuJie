package model

import "github.com/thekujie/server/internal/domain"

// TableView is a table as staff see it. A legacy table (created before 0011) has only the
// token hash, so there is nothing to print until an admin regenerates it: qr_url is null.
type TableView struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Active  bool    `json:"active"`
	QRURL   *string `json:"qr_url"`
	Version int64   `json:"version"`
}

func NewTableView(base string, t domain.Table) TableView {
	v := TableView{ID: t.ID, Name: t.Name, Active: t.Active, Version: t.Version}
	if t.Code != "" && base != "" {
		u := base + "/#/t/" + t.Code
		v.QRURL = &u
	}
	return v
}

type CatalogResponse struct {
	Categories   []domain.MenuCategory `json:"categories"`
	Items        []domain.MenuItem     `json:"items"`
	OptionGroups []domain.OptionGroup  `json:"option_groups"`
}

type ServiceStatusResponse struct {
	OrderingOpen  bool   `json:"ordering_open"`
	Status        string `json:"status"`
	TakeawayFeeRp int64  `json:"takeaway_fee_rp"`
}
