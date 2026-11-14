package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// One takeaway order must show the same fee and total to customer, staff
// (detail + list) and the sync feed; removed_items is always an array.
func TestOrderTotalsParityCustomerStaffSync(t *testing.T) {
	h, admin, _ := qaFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	var fee int64 = qaTakeawayFee(t, h, admin)
	body := fmt.Sprintf(`{"order_id":"par1","service_type":"takeaway","accepted_total_rp":%d,"items":[{"item_id":"x-par1","menu_id":%q,"quantity":1}]}`, price+fee, item)
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "par1", body); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	cust := contractData(t, guestCall(h, "GET", "/api/v1/customer/orders/par1", cookie, "", "").Body.String())
	staffGet := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer "+admin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	code, _ := cust["order_code"].(string)
	detail := staffGet("/api/v1/staff/orders/" + code)
	if detail.Code != 200 {
		t.Fatalf("detail: %d %s", detail.Code, detail.Body.String())
	}
	sd := contractData(t, detail.Body.String())
	if arr, ok := sd["removed_items"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("staff removed_items must be []: %v", sd["removed_items"])
	}
	status, _ := cust["order_status"].(string)
	var list struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	json.Unmarshal(staffGet("/api/v1/staff/orders?status="+status).Body.Bytes(), &list)
	var ld map[string]any
	for _, o := range list.Data.Items {
		if o["order_id"] == "par1" {
			ld = o
		}
	}
	if ld == nil {
		t.Fatalf("order not in staff list (status %s)", status)
	}
	var sync struct {
		Data struct {
			Changes []struct {
				Type string         `json:"type"`
				Data map[string]any `json:"data"`
			} `json:"changes"`
		} `json:"data"`
	}
	json.Unmarshal(staffGet("/api/v1/sync/changes?limit=200").Body.Bytes(), &sync)
	var sy map[string]any
	for _, c := range sync.Data.Changes {
		if c.Type == "order.upsert" && c.Data["order_id"] == "par1" {
			sy = c.Data
		}
	}
	if sy == nil {
		t.Fatal("no order.upsert for par1")
	}
	if arr, ok := sy["removed_items"].([]any); !ok || len(arr) != 0 {
		t.Fatalf("sync removed_items must be []: %v", sy["removed_items"])
	}
	for name, m := range map[string]map[string]any{"staff detail": sd, "sync": sy} {
		its, _ := m["items"].([]any)
		if len(its) == 0 {
			t.Fatalf("%s items empty", name)
		}
		if id, ok := its[0].(map[string]any)["menu_id"].(string); !ok || id != item {
			t.Errorf("%s items[0].menu_id = %v, want %q", name, its[0].(map[string]any)["menu_id"], item)
		}
	}
	if fmt.Sprint(cust["total_due_rp"]) != fmt.Sprint(price+fee) || fee == 0 {
		t.Fatalf("customer total %v want %d (fee %d)", cust["total_due_rp"], price+fee, fee)
	}
	for name, m := range map[string]map[string]any{"staff detail": sd, "staff list": ld, "sync": sy} {
		for _, k := range []string{"total_due_rp", "takeaway_fee_rp"} {
			if fmt.Sprint(m[k]) != fmt.Sprint(cust[k]) {
				t.Errorf("%s %s = %v, customer = %v", name, k, m[k], cust[k])
			}
		}
	}
}

func qaTakeawayFee(t *testing.T, h http.Handler, admin string) int64 {
	t.Helper()
	r := httptest.NewRequest("GET", "/api/v1/customer/service-status", nil)
	_ = admin
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var s struct {
		Data struct {
			Fee int64 `json:"takeaway_fee_rp"`
		} `json:"data"`
	}
	json.Unmarshal(w.Body.Bytes(), &s)
	return s.Data.Fee
}
