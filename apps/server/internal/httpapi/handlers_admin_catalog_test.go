package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
)

// T057 masters: the admin editor needs every category and work group,
// including inactive rows with their version, while a cashier must not see
// the master data at all.
func TestAdminCatalogMastersListInactiveRowsAndVersions(t *testing.T) {
	h, _, admin, cashier := qrisFixture(t)
	qaAction(t, h, admin, "catalog.upsert_category", map[string]any{"category_id": "C2", "name": "Makanan", "active": true, "version": 0})
	qaAction(t, h, admin, "catalog.upsert_category", map[string]any{"category_id": "C3", "name": "Beku", "active": false, "version": 0})
	qaAction(t, h, admin, "catalog.upsert_work_group", map[string]any{"group_id": "WG2", "name": "Dapur", "active": false, "version": 0})

	for _, tc := range []struct{ path, key string }{
		{"/api/v1/admin/catalog/categories", "categories"},
		{"/api/v1/admin/catalog/work-groups", "work_groups"},
	} {
		if rec := doRequest(t, h, "GET", tc.path, "", ""); rec.Code != 401 {
			t.Fatalf("anonymous %s = %d", tc.path, rec.Code)
		}
		if rec := doRequest(t, h, "GET", tc.path, cashier, ""); rec.Code != 403 {
			t.Fatalf("cashier %s = %d %s", tc.path, rec.Code, rec.Body.String())
		}
		rec := doRequest(t, h, "GET", tc.path, admin, "")
		if rec.Code != 200 {
			t.Fatalf("admin %s = %d %s", tc.path, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Fatalf("%s content-type = %s", tc.path, ct)
		}
		var body struct {
			Data struct {
				Categories []struct {
					ID      string `json:"category_id"`
					Active  bool   `json:"active"`
					Version int64  `json:"version"`
				} `json:"categories"`
				WorkGroups []struct {
					ID      string `json:"group_id"`
					Active  bool   `json:"active"`
					Version int64  `json:"version"`
				} `json:"work_groups"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s body: %v", tc.path, err)
		}
		if tc.key == "categories" {
			if len(body.Data.Categories) < 2 {
				t.Fatalf("categories = %d, master list must include every row", len(body.Data.Categories))
			}
			var inactive bool
			for _, c := range body.Data.Categories {
				if c.ID == "C1" && (c.Version < 1 || !c.Active) {
					t.Fatalf("C1 = %+v, version must be quoted", c)
				}
				if !c.Active {
					inactive = true
				}
			}
			if !inactive {
				t.Fatal("master list must include inactive categories")
			}
		} else {
			var wg2 *struct {
				ID      string `json:"group_id"`
				Active  bool   `json:"active"`
				Version int64  `json:"version"`
			}
			for i := range body.Data.WorkGroups {
				if body.Data.WorkGroups[i].ID == "WG2" {
					wg2 = &body.Data.WorkGroups[i]
				}
			}
			if wg2 == nil || wg2.Active || wg2.Version != 1 {
				t.Fatalf("WG2 = %+v, inactive row with version 1 must be listed", wg2)
			}
		}
	}
}

// The master version quoted by the editor is the one the upsert action
// verifies: a stale version must be rejected with VERSION_CONFLICT, proving
// the read endpoint and the existing mutation agree on state.
func TestAdminMastersVersionDrivesUpsertConflict(t *testing.T) {
	h, _, admin, _ := qrisFixture(t)
	rec := doRequest(t, h, "GET", "/api/v1/admin/catalog/work-groups", admin, "")
	if rec.Code != 200 {
		t.Fatalf("work groups = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data struct {
			WorkGroups []struct {
				ID      string `json:"group_id"`
				Version int64  `json:"version"`
			} `json:"work_groups"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var version int64 = -1
	for _, g := range body.Data.WorkGroups {
		if g.ID == "WG1" {
			version = g.Version
		}
	}
	if version < 1 {
		t.Fatalf("WG1 missing from masters: %+v", body.Data.WorkGroups)
	}
	code, resp := qaAction(t, h, admin, "catalog.upsert_work_group", map[string]any{"group_id": "WG1", "name": "Bar", "active": true, "version": version + 5})
	if code != 409 || !strings.Contains(resp, "VERSION_CONFLICT") {
		t.Fatalf("stale version upsert = %d %s, want 409 VERSION_CONFLICT", code, resp)
	}
}
