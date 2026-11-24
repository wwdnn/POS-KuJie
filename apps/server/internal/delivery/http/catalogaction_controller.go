package http

import (
	"encoding/json"

	"github.com/thekujie/server/internal/entity"
	"github.com/thekujie/server/internal/model"
	"github.com/thekujie/server/internal/usecase"
)

func decodePayload(raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return model.ErrInvalidAction
	}
	return nil
}

func result[T any](v T, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func tableResult(base string, t entity.Table, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(model.NewTableView(base, t))
}

// RegisterCatalogActions adds the catalog, table, ticket and rounding actions (all admin only
// except menu.set_availability, which the kitchen uses).
func RegisterCatalogActions(c *ActionController, admin *usecase.CatalogAdminUseCase, branding *usecase.BrandingUseCase, settings *usecase.SettingsUseCase) {
	reg := func(t string, cashier bool, f func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error)) {
		c.Register(t, usecase.ActionHandler{Cashier: cashier, Apply: f})
	}
	reg("catalog.set_menu_active", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			MenuID          string `json:"menu_id"`
			Active          *bool  `json:"active"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := decodePayload(in.Payload, &p); err != nil || p.Active == nil {
			return nil, model.ErrInvalidAction
		}
		return result(admin.SetActive(tx, p.MenuID, *p.Active, p.ExpectedVersion))
	})
	reg("catalog.copy_option_group", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			SourceGroupID string `json:"source_group_id"`
			GroupID       string `json:"group_id"`
			Name          string `json:"name"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(admin.CopyOptionGroup(tx, p.SourceGroupID, p.GroupID, p.Name))
	})
	reg("catalog.upsert_category", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p entity.MenuCategory
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(admin.UpsertCategory(tx, p))
	})
	reg("catalog.upsert_work_group", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p entity.WorkGroup
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(admin.UpsertWorkGroup(tx, p))
	})
	reg("catalog.upsert_menu", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p entity.MenuItemView
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(admin.UpsertMenuItem(tx, p))
	})
	reg("catalog.upsert_option_group", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p entity.OptionGroup
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(admin.UpsertOptionGroup(tx, p))
	})
	reg("table.set_active", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			TableID         string `json:"table_id"`
			Active          *bool  `json:"active"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := decodePayload(in.Payload, &p); err != nil || p.Active == nil {
			return nil, model.ErrInvalidAction
		}
		t, err := admin.SetTableActive(tx, p.TableID, *p.Active, p.ExpectedVersion)
		return tableResult(in.Base, t, err)
	})
	reg("table.regenerate_qr", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			TableID         string `json:"table_id"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		t, err := admin.RegenerateTableQR(tx, p.TableID, p.ExpectedVersion)
		return tableResult(in.Base, t, err)
	})
	reg("table.upsert", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			ID      string `json:"table_id"`
			Name    string `json:"name"`
			Code    string `json:"code"`
			Active  *bool  `json:"active"`
			Version int64  `json:"version"`
		}
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		t, err := admin.UpsertTable(tx, entity.Table{ID: p.ID, Name: p.Name, Code: p.Code, Version: p.Version}, p.Active)
		return tableResult(in.Base, t, err)
	})
	reg("group.ticket_update", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			GroupID          string `json:"group_id"`
			Title            string `json:"title"`
			Footer           string `json:"footer"`
			ExpectedRevision *int64 `json:"expected_revision"`
		}
		if err := decodePayload(in.Payload, &p); err != nil || p.ExpectedRevision == nil {
			return nil, model.ErrInvalidAction
		}
		return result(branding.SetTicketTemplate(tx, p.GroupID, p.Title, p.Footer, *p.ExpectedRevision, in.Actor.ID))
	})
	reg("menu.set_availability", true, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p struct {
			MenuID          string `json:"menu_id"`
			Available       *bool  `json:"available"`
			SoldOut         *bool  `json:"sold_out"`
			ExpectedVersion int64  `json:"expected_version"`
		}
		if err := decodePayload(in.Payload, &p); err != nil || (p.Available == nil && p.SoldOut == nil) {
			return nil, model.ErrInvalidAction
		}
		available := p.Available != nil && *p.Available
		if p.Available == nil {
			available = !*p.SoldOut
		}
		return result(admin.SetAvailability(tx, p.MenuID, available, p.ExpectedVersion))
	})
	reg("settings.update_rounding", false, func(tx usecase.Tx, in usecase.ActionInput) (json.RawMessage, error) {
		var p entity.RoundingSettings
		if err := decodePayload(in.Payload, &p); err != nil {
			return nil, err
		}
		return result(settings.UpdateTx(tx, p))
	})
}
