package httpapi

import (
	"fmt"
	"net/http"
	"testing"
)

// Riwayat lists paid orders newest first for both roles, pages by cursor, and
// treats a typed % as plain text.
func TestStaffTransactionsListPagesAndFilters(t *testing.T) {
	handler, admin, cashier := p6Setup(t)
	for i, id := range []string{"cash-a", "cash-b"} {
		res := p6Push(t, handler, cashier, fmt.Sprintf(`{"actions":[{"action_id":"tx%d","type":"order.record_cash_sale","device_sequence":%d,"occurred_at":"2026-11-05T02:0%d:00Z","payload":{"order_id":"%s","service_type":"dine_in","items":[{"item_id":"i1","menu_id":"M1","quantity":1}],"accepted_total_rp":22000,"cash_tendered_rp":50000}}]}`, i, i+1, i+5, id))
		if res[0]["outcome"] != "accepted" {
			t.Fatalf("seed %s: %v", id, res[0])
		}
	}
	for _, token := range []string{cashier, admin} {
		code, out := p6Get(t, handler, token, "/api/v1/staff/transactions")
		items := out["data"].(map[string]any)["items"].([]any)
		if code != http.StatusOK || len(items) != 2 {
			t.Fatalf("list = %d %v", code, out)
		}
		first := items[0].(map[string]any)
		if first["method"] != "cash" || first["total_rp"].(float64) != 22000 {
			t.Fatalf("row = %v", first)
		}
	}
	_, page := p6Get(t, handler, cashier, "/api/v1/staff/transactions?limit=1")
	data := page["data"].(map[string]any)
	cursor, _ := data["next_cursor"].(string)
	if len(data["items"].([]any)) != 1 || cursor == "" {
		t.Fatalf("page 1 = %v", data)
	}
	_, rest := p6Get(t, handler, cashier, "/api/v1/staff/transactions?limit=1&cursor="+cursor)
	if d := rest["data"].(map[string]any); len(d["items"].([]any)) != 1 || d["next_cursor"] != nil {
		t.Fatalf("page 2 = %v", d)
	}
	for q, want := range map[string]int{"%25": 0, "nomatch": 0, "A-02": 1, "a-01": 1, "P-0": 2} {
		_, out := p6Get(t, handler, cashier, "/api/v1/staff/transactions?q="+q)
		if n := len(out["data"].(map[string]any)["items"].([]any)); n != want {
			t.Fatalf("q=%s got %d want %d", q, n, want)
		}
	}
	_, out := p6Get(t, handler, cashier, "/api/v1/staff/transactions?refund=pending")
	if n := len(out["data"].(map[string]any)["items"].([]any)); n != 0 {
		t.Fatalf("refund filter = %d", n)
	}
	if code, _ := p6Get(t, handler, cashier, "/api/v1/staff/transactions?cursor=bad"); code != http.StatusBadRequest {
		t.Fatalf("bad cursor = %d", code)
	}
}
