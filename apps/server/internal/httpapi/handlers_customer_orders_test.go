package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// guestCall is one guest request with cookie, CSRF, and optional key.
func guestCall(h http.Handler, method, path, cookie, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cookie", cookie)
	r.Header.Set("X-CSRF-Token", customerCSRF(h, cookie))
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func guestBasket(id string, total int64, item string, qty int) string {
	return fmt.Sprintf(`{"order_id":%q,"service_type":"dine_in","accepted_total_rp":%d,"items":[{"item_id":"x-%s","menu_id":%q,"quantity":%d}]}`, id, total, id, item, qty)
}

func TestCustomerIdempotencyKey(t *testing.T) {
	h, _, _ := qaFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	body := guestBasket("k1", price, item, 1)
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "", body); w.Code != 400 {
		t.Fatalf("no header: %d, want 400", w.Code)
	}
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "other", body); w.Code != 400 {
		t.Fatalf("key differs from order_id: %d, want 400", w.Code)
	}
}

func TestCustomerRetryAndSubmissionLookup(t *testing.T) {
	h, _, _ := qaFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	if w := guestCall(h, "GET", "/api/v1/customer/submissions/s1", cookie, "", ""); w.Code != 404 || !strings.Contains(w.Body.String(), "not_found") {
		t.Fatalf("before send: %d %s", w.Code, w.Body.String())
	}
	body := guestBasket("s1", price, item, 1)
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "s1", body); w.Code != 201 {
		t.Fatalf("first: %d %s", w.Code, w.Body.String())
	}
	if w := guestCall(h, "GET", "/api/v1/customer/submissions/s1", cookie, "", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"created"`) {
		t.Fatalf("after send: %d %s", w.Code, w.Body.String())
	}
	// same key, same basket (line ids may differ): the first order, not a second
	again := strings.ReplaceAll(body, "x-s1", "other-line-id")
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "s1", again); w.Code != 200 {
		t.Fatalf("retry: %d %s", w.Code, w.Body.String())
	}
	// same key, different basket: refused
	if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, "s1", guestBasket("s1", price, item, 2)); w.Code != 409 || !strings.Contains(w.Body.String(), "IDEMPOTENCY_CONFLICT") {
		t.Fatalf("different basket: %d %s", w.Code, w.Body.String())
	}
	// another guest cannot see this submission
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	if w := guestCall(h, "GET", "/api/v1/customer/submissions/s1", cookiesOf(rec), "", ""); w.Code != 404 || !strings.Contains(w.Body.String(), "not_found") {
		t.Fatalf("foreign guest: %d %s", w.Code, w.Body.String())
	}
}

func TestCustomerConcurrentSameKeyMakesOneOrder(t *testing.T) {
	h, pool, _, _ := qrisFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	body := guestBasket("c1", price, item, 1)
	codes := make(chan int, 6)
	for i := 0; i < 6; i++ {
		go func() { codes <- guestCall(h, "POST", "/api/v1/customer/orders", cookie, "c1", body).Code }()
	}
	created := 0
	for i := 0; i < 6; i++ {
		switch c := <-codes; c {
		case 201:
			created++
		case 200:
		default:
			t.Fatalf("code %d", c)
		}
	}
	if created != 1 || count(t, pool, `select count(*) from orders where id='c1'`) != 1 {
		t.Fatalf("created=%d, want exactly one", created)
	}
}

func TestCustomerOrderListKeysetSummaryAndReceipt(t *testing.T) {
	h, pool, _, cashier := qrisFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	// one guest, five orders, each paid so the next may be placed
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("l%d", i)
		if w := guestCall(h, "POST", "/api/v1/customer/orders", cookie, id, guestBasket(id, price, item, 1)); w.Code != 201 {
			t.Fatalf("order %d: %d %s", i, w.Code, w.Body.String())
		}
		if i == 0 {
			if w := guestCall(h, "GET", "/api/v1/customer/orders/l0/receipt", cookie, "", ""); w.Code != 409 || !strings.Contains(w.Body.String(), "RECEIPT_UNAVAILABLE") {
				t.Fatalf("receipt before payment: %d %s", w.Code, w.Body.String())
			}
		}
		if code := qaClaim(t, h, cookie, id); code != 200 {
			t.Fatalf("claim %d: %d", i, code)
		}
		if code, b := qaVerify(t, h, cashier, id, "ref-"+id, price); code != 200 {
			t.Fatalf("verify %d: %d %s", i, code, b)
		}
		// same created_at for two rows would be the hard case for a keyset
		if i%2 == 1 {
			pool.Exec(t.Context(), `update orders set created_at=(select created_at from orders where id=$1) where id=$2`, fmt.Sprintf("l%d", i-1), id)
		}
	}
	var seen []string
	cursor := ""
	for pages := 0; pages < 10; pages++ {
		path := "/api/v1/customer/orders?limit=2"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		w := guestCall(h, "GET", path, cookie, "", "")
		var out struct {
			Data struct {
				Items []struct {
					OrderID     string `json:"order_id"`
					Refund      struct{ Status string }
					Receipt     struct{ Available bool }
					Fulfillment []struct {
						RequiredQty int64 `json:"required_qty"`
					}
				}
				Next *string `json:"next_cursor"`
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("page: %d %s", w.Code, w.Body.String())
		}
		for _, it := range out.Data.Items {
			seen = append(seen, it.OrderID)
			if it.Refund.Status != "none" || !it.Receipt.Available || len(it.Fulfillment) == 0 || it.Fulfillment[0].RequiredQty != 1 {
				t.Fatalf("summary of %s = %+v", it.OrderID, it)
			}
		}
		if out.Data.Next == nil {
			break
		}
		cursor = *out.Data.Next
	}
	if len(seen) != 5 {
		t.Fatalf("saw %v, want 5 distinct orders", seen)
	}
	uniq := map[string]bool{}
	for _, id := range seen {
		uniq[id] = true
	}
	if len(uniq) != 5 {
		t.Fatalf("duplicates across pages: %v", seen)
	}
	if w := guestCall(h, "GET", "/api/v1/customer/orders?cursor=forged", cookie, "", ""); w.Code != 400 {
		t.Fatalf("forged cursor: %d", w.Code)
	}
	if w := guestCall(h, "GET", "/api/v1/customer/orders?limit=101", cookie, "", ""); w.Code != 400 {
		t.Fatalf("limit 101: %d", w.Code)
	}
	if w := guestCall(h, "GET", "/api/v1/customer/orders/l0/receipt", cookie, "", ""); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte("ref-l0")) {
		t.Fatalf("receipt: %d %s", w.Code, w.Body.String())
	}
	// another guest gets neither detail nor receipt
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	other := cookiesOf(rec)
	for _, p := range []string{"/api/v1/customer/orders/l0", "/api/v1/customer/orders/l0/receipt"} {
		if w := guestCall(h, "GET", p, other, "", ""); w.Code != 404 {
			t.Fatalf("%s as other guest: %d", p, w.Code)
		}
	}
}

func TestCustomerRefundSummaryFollowsRefundState(t *testing.T) {
	h, _, _, cashier := qrisFixture(t)
	price, item := qaPrice(t, h), qaMenuItem(t, h)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"T1"}`)))
	cookie := cookiesOf(rec)
	guestCall(h, "POST", "/api/v1/customer/orders", cookie, "r1", guestBasket("r1", price, item, 1))
	qaClaim(t, h, cookie, "r1")
	qaVerify(t, h, cashier, "r1", "RF-1", price)
	w := doRequest(t, h, "POST", "/api/v1/staff/orders/r1/link-double-payment", cashier, fmt.Sprintf(`{"provider_reference":"RF-2","amount_rp":%d}`, price))
	var linked struct {
		Data struct {
			Refunds []struct {
				ID string `json:"refund_id"`
			}
		}
	}
	json.Unmarshal(w.Body.Bytes(), &linked)
	if w.Code != 200 || len(linked.Data.Refunds) == 0 {
		t.Fatalf("link: %d %s", w.Code, w.Body.String())
	}
	refund := func() (string, int64, int64) {
		var out struct {
			Data struct {
				Refund struct {
					Status    string `json:"status"`
					TotalRp   int64  `json:"total_rp"`
					PendingRp int64  `json:"pending_rp"`
				}
			}
		}
		json.Unmarshal(guestCall(h, "GET", "/api/v1/customer/orders/r1", cookie, "", "").Body.Bytes(), &out)
		return out.Data.Refund.Status, out.Data.Refund.TotalRp, out.Data.Refund.PendingRp
	}
	if s, total, pending := refund(); s != "pending" || total != price || pending != price {
		t.Fatalf("before: %s %d %d", s, total, pending)
	}
	doRequest(t, h, "POST", "/api/v1/staff/refunds/"+linked.Data.Refunds[0].ID+"/complete", cashier, `{"method":"cash","cash_account_id":"drawer"}`)
	if s, total, pending := refund(); s != "done" || total != price || pending != 0 {
		t.Fatalf("after: %s %d %d", s, total, pending)
	}
}
