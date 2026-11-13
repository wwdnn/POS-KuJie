package httpapi

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReserveFlowKitchenConfirmThenList(t *testing.T) {
	h, pool, admin, cashier := qrisFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	ctx := context.Background()

	// FR84: entry+table together, or neither, is rejected.
	for _, body := range []string{`{}`, `{"table_id":"T1","entry":"reserve"}`, `{"entry":"x"}`} {
		bad := httptest.NewRecorder()
		h.ServeHTTP(bad, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(body)))
		if bad.Code != 400 {
			t.Fatalf("session %s = %d, want 400", body, bad.Code)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"entry":"reserve"}`)))
	if rec.Code != 200 && rec.Code != 201 {
		t.Fatalf("reserve session = %d %s", rec.Code, rec.Body.String())
	}
	cookie := cookiesOf(rec)
	// dine_in over a reserve session is refused.
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "rs0", guestBasket("rs0", price, item, 1)); w.Code != 400 {
		t.Fatalf("dine_in on reserve session = %d", w.Code)
	}
	two := fmt.Sprintf(`{"order_id":"rs1","service_type":"reserve","accepted_total_rp":%d,"items":[{"item_id":"a1","menu_id":%q,"quantity":1},{"item_id":"a2","menu_id":%q,"quantity":1}]}`, price*2, item, item)
	w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "rs1", two)
	if w.Code != 201 && w.Code != 200 {
		t.Fatalf("reserve order = %d %s", w.Code, w.Body.String())
	}
	// FR84 + FR19: no table, waiting for the kitchen, no payment window yet.
	status, _, _, _, table, deadline := orderRow(t, pool, "rs1")
	if status != "awaiting_kitchen" || table != nil || deadline != nil {
		t.Fatalf("got %s table=%v deadline=%v", status, table, deadline)
	}
	if strings.Contains(w.Body.String(), "qris") {
		t.Fatalf("payment instructions leaked before kitchen confirmation: %s", w.Body.String())
	}
	if code := qaClaim(t, h, cookie, "rs1"); code != 409 {
		t.Fatalf("claim before confirm = %d, want 409", code)
	}
	var version int64
	_ = pool.QueryRow(ctx, `select version from orders where id='rs1'`).Scan(&version)
	if code, _ := qaAction(t, h, cashier, "reserve.confirm", map[string]any{"order_id": "rs1", "expected_version": version + 3}); code != 409 {
		t.Fatalf("stale confirm = %d", code)
	}
	if code, _ := qaAction(t, h, cashier, "reserve.confirm", map[string]any{"order_id": "rs1", "expected_version": version, "unavailable_item_ids": []string{"nope"}}); code != 400 {
		t.Fatalf("unknown line = %d", code)
	}
	// FR20: one of two lines unavailable (line ids are server-assigned).
	var line1, line2 string
	_ = pool.QueryRow(ctx, `select min(id), max(id) from order_items where order_id='rs1'`).Scan(&line1, &line2)
	if code, out := qaAction(t, h, cashier, "reserve.confirm", map[string]any{"order_id": "rs1", "expected_version": version, "unavailable_item_ids": []string{line2}}); code != 200 {
		t.Fatalf("confirm = %d %s", code, out)
	}
	var total int64
	var status2 string
	_ = pool.QueryRow(ctx, `select order_status,total_rp from orders where id='rs1'`).Scan(&status2, &total)
	if status2 != "awaiting_payment" || total != price {
		t.Fatalf("after confirm %s total=%d want %d", status2, total, price)
	}
	if n := count(t, pool, `select count(*) from order_items where order_id='rs1' and id=$1`, line1); n != 1 {
		t.Fatalf("lines = %d", n)
	}
	if n := count(t, pool, `select count(*) from reserve_unavailable_items where order_id='rs1'`); n != 1 {
		t.Fatalf("unavailable record = %d", n)
	}
	// removed_items: the guest reads what was dropped without client storage.
	got := contractData(t, guestCall(h, "GET", "/api/v1/customer/orders/rs1", cookie, "", "").Body.String())
	removed, _ := got["removed_items"].([]any)
	first, _ := removed[0].(map[string]any)
	if len(removed) != 1 || first["id"] != line2 || first["name_snapshot"] == "" {
		t.Fatalf("removed_items = %v", got["removed_items"])
	}
	if code, _ := qaAction(t, h, cashier, "reserve.confirm", map[string]any{"order_id": "rs1", "expected_version": version + 1}); code != 409 {
		t.Fatalf("second confirm = %d, want 409", code)
	}
	// everything unavailable: cancelled.
	one := fmt.Sprintf(`{"order_id":"rs2","service_type":"reserve","accepted_total_rp":%d,"items":[{"item_id":"b1","menu_id":%q,"quantity":1}]}`, price, item)
	rec = httptest.NewRecorder() // one open order per guest session: use a fresh one
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"entry":"reserve"}`)))
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookiesOf(rec), "rs2", one); w.Code != 201 && w.Code != 200 {
		t.Fatalf("rs2 = %d %s", w.Code, w.Body.String())
	}
	var only string
	_ = pool.QueryRow(ctx, `select id from order_items where order_id='rs2'`).Scan(&only)
	_ = pool.QueryRow(ctx, `select version from orders where id='rs2'`).Scan(&version)
	if code, out := qaAction(t, h, admin, "reserve.confirm", map[string]any{"order_id": "rs2", "expected_version": version, "unavailable_item_ids": []string{only}}); code != 200 {
		t.Fatalf("cancel confirm = %d %s", code, out)
	}
	if s, _, _, _, _, _ := orderRow(t, pool, "rs2"); s != "cancelled" {
		t.Fatalf("rs2 = %s", s)
	}
	// FR25: only paid reserves appear; unauthenticated is refused.
	if _, err := pool.Exec(ctx, `update orders set order_status='reserve_paid' where id='rs1'`); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/api/v1/staff/reserves?q=", nil)
	req.Header.Set("Authorization", "Bearer "+cashier)
	lr := httptest.NewRecorder()
	h.ServeHTTP(lr, req)
	if lr.Code != 200 || !strings.Contains(lr.Body.String(), `"rs1"`) || strings.Contains(lr.Body.String(), `"rs2"`) {
		t.Fatalf("list = %d %s", lr.Code, lr.Body.String())
	}
	lr = httptest.NewRecorder()
	h.ServeHTTP(lr, httptest.NewRequest("GET", "/api/v1/staff/reserves", nil))
	if lr.Code != 401 {
		t.Fatalf("anon list = %d", lr.Code)
	}
}
