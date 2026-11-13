package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func contractData(t *testing.T, body string) map[string]any {
	t.Helper()
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &env); err != nil || env.Data == nil {
		t.Fatalf("bad body %v: %s", err, body)
	}
	return env.Data
}

// 201, replay (200) and GET must carry the same order shape.
func TestCustomerOrderContractParity(t *testing.T) {
	h, _, _ := qaFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	body := guestBasket("c1", price, item, 1)
	created := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "c1", body)
	replay := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "c1", body)
	got := guestCall(h, "GET", "/api/v1/customer/orders/c1", cookie, "", "")
	if created.Code != 201 || replay.Code != 200 || got.Code != 200 {
		t.Fatalf("codes %d %d %d: %s", created.Code, replay.Code, got.Code, replay.Body.String())
	}
	c, r, g := contractData(t, created.Body.String()), contractData(t, replay.Body.String()), contractData(t, got.Body.String())
	table, _ := c["table"].(map[string]any)
	if table == nil || table["name"] != "Meja 1" || table["table_id"] != "T1" {
		t.Fatalf("201 table incomplete: %v", c["table"])
	}
	items, _ := r["items"].([]any)
	started, _ := r["checkout"].(map[string]any)["started_at"].(string)
	if len(items) != 1 || r["operational_session_id"] == "" || strings.HasPrefix(started, "0001") {
		t.Fatalf("replay thin: %s", replay.Body.String())
	}
	for _, key := range []string{"table", "items", "operational_session_id", "takeaway_fee_rp", "checkout", "total_due_rp", "order_code", "fulfillment", "refund", "receipt"} {
		for name, m := range map[string]map[string]any{"201": c, "replay": r} {
			if fmt.Sprint(m[key]) != fmt.Sprint(g[key]) {
				t.Errorf("%s %s = %v, GET = %v", name, key, m[key], g[key])
			}
		}
	}
}

func TestCustomerOrderValidationMessages(t *testing.T) {
	h, _, _ := qaFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	line := func(extra string) string {
		return fmt.Sprintf(`{"service_type":"dine_in","accepted_total_rp":%d,"items":[{"menu_id":%q,"quantity":1%s}]}`, price, item, extra)
	}
	for i, tc := range []struct {
		name, body string
		code       int
		want       string
		field      string
		errCode    string
	}{
		{"unknown option", line(`,"option_ids":["NOPE"]`), 400, "opsi yang tidak dikenal", "items[0].option_ids", "OPTION_UNKNOWN"},
		{"qty 0", strings.Replace(line(""), `"quantity":1`, `"quantity":0`, 1), 400, "Jumlah per menu", "items[0].quantity", "QUANTITY_INVALID"},
		{"qty 100", strings.Replace(line(""), `"quantity":1`, `"quantity":100`, 1), 400, "Jumlah per menu", "items[0].quantity", "QUANTITY_INVALID"},
		{"notes long", line(`,"notes":"` + strings.Repeat("a", 201) + `"`), 400, "Catatan maksimal 200", "items[0].notes", "NOTES_TOO_LONG"},
		{"service type", strings.Replace(line(""), "dine_in", "reserve", 1), 400, "Jenis layanan", "service_type", "SERVICE_TYPE_MISMATCH"},
		{"empty items", fmt.Sprintf(`{"service_type":"dine_in","accepted_total_rp":%d,"items":[]}`, price), 400, "minimal satu menu", "items", "ITEMS_EMPTY"},
		{"unavailable menu", strings.Replace(line(""), item, "NO-SUCH-MENU", 1), 404, "habis atau tidak aktif", "items[0].menu_id", "ITEM_UNAVAILABLE"},
	} {
		w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, fmt.Sprintf("v%d", i), tc.body)
		out := w.Body.String()
		if w.Code != tc.code || !strings.Contains(out, tc.want) {
			t.Errorf("%s: %d %s", tc.name, w.Code, out)
		}
		if tc.code == 400 && !strings.Contains(out, `"code":"INVALID_INPUT"`) {
			t.Errorf("%s: code %s", tc.name, out)
		}
		var prob struct {
			Errors []fieldError `json:"errors"`
		}
		if err := json.Unmarshal([]byte(out), &prob); err != nil || len(prob.Errors) != 1 ||
			prob.Errors[0].Field != tc.field || prob.Errors[0].Code != tc.errCode || prob.Errors[0].Message == "" {
			t.Errorf("%s: errors[] = %+v (%v) want %s/%s", tc.name, prob.Errors, err, tc.field, tc.errCode)
		}
	}
}
