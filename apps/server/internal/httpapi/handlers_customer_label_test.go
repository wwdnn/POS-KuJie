package httpapi

import (
	"fmt"
	"strings"
	"testing"
)

// FR122: counter orders carry one required label (1..60 after trim); old outbox rows without it fall back to ”.
func TestQRISSaleCustomerLabelValidation(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	sale := func(id string, label any) map[string]any {
		p := qrisSale(id, qrisSaleTotal)
		if label == nil {
			delete(p, "customer_label")
		} else {
			p["customer_label"] = label
		}
		return p
	}
	for name, tc := range map[string]struct {
		label any
		want  int
	}{
		"missing":    {nil, 400},
		"empty":      {"", 400},
		"blank":      {"   ", 400},
		"61 chars":   {strings.Repeat("x", 61), 400},
		"60 chars":   {strings.Repeat("x", 60), 200},
		"trimmed ok": {"  Budi  ", 200},
		"esc":        {"Bu\x1bdi", 400},
		"newline":    {"Bu\ndi", 400},
		"tab":        {"Bu\tdi", 400},
		"nbsp only":  {"\u00a0\u00a0", 400},
		"emoji 60":   {strings.Repeat("🙂", 60), 200},
	} {
		code, body := qaAction(t, h, cashier, "order.create_qris_sale", sale("q-"+strings.ReplaceAll(name, " ", ""), tc.label))
		if code != tc.want || (tc.want == 400 && !strings.Contains(body, "INVALID_CUSTOMER_LABEL")) {
			t.Errorf("%s = %d %s, want %d", name, code, body, tc.want)
		}
	}
	var got string
	if err := pool.QueryRow(t.Context(), `select customer_label from orders where id='q-trimmedok'`).Scan(&got); err != nil || got != "Budi" {
		t.Fatalf("label = %q %v", got, err)
	}
	if n := count(t, pool, `select count(*) from orders`); n != 3 {
		t.Fatalf("orders = %d, rejected labels must not create orders", n)
	}
}

func TestCashSaleCustomerLabelStoredSearchedAndLegacyFallback(t *testing.T) {
	handler, _, cashier := p6Setup(t)
	push := func(id, label string) string {
		field := ""
		if label != "" {
			field = fmt.Sprintf(`"customer_label":%q,`, label)
		}
		res := p6Push(t, handler, cashier, fmt.Sprintf(`{"actions":[{"action_id":"a-%s","type":"order.record_cash_sale","device_sequence":1,"occurred_at":"2026-11-05T02:05:00Z","payload":{%s"order_id":"%s","service_type":"takeaway","items":[{"item_id":"i1","menu_id":"M1","quantity":1}],"accepted_total_rp":24000,"cash_tendered_rp":50000}}]}`, id, field, id))
		return fmt.Sprint(res[0]["outcome"])
	}
	if o := push("new1", "Budi Santoso"); o != "accepted" {
		t.Fatalf("new1 = %s", o)
	}
	if o := push("old1", ""); o != "accepted" { // outbox lama tanpa field: tidak ditolak
		t.Fatalf("legacy = %s", o)
	}
	if o := push("bad1", strings.Repeat("x", 61)); o != "rejected" {
		t.Fatalf("61 chars = %s", o)
	}
	for q, want := range map[string]int{"budi": 1, "SANTOSO": 1, "nobody": 0} {
		_, out := p6Get(t, handler, cashier, "/api/v1/staff/transactions?q="+q)
		if n := len(out["data"].(map[string]any)["items"].([]any)); n != want {
			t.Errorf("search %q = %d, want %d", q, n, want)
		}
	}
	_, out := p6Get(t, handler, cashier, "/api/v1/staff/orders?status=queued")
	seen := map[string]string{}
	for _, o := range out["data"].(map[string]any)["items"].([]any) {
		m := o.(map[string]any)
		seen[fmt.Sprint(m["order_id"])] = fmt.Sprint(m["customer_label"])
	}
	for _, o := range out["data"].(map[string]any)["items"].([]any) {
		m := o.(map[string]any)
		_, missing := m["customer_label_missing"]
		if m["source"] != "counter" || missing != (m["order_id"] == "old1") {
			t.Errorf("order json = %v", m)
		}
	}
	if seen["new1"] != "Budi Santoso" || seen["old1"] != "" || len(seen) != 2 {
		t.Fatalf("queue labels = %v", seen)
	}
}
