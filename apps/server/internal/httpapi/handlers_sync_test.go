package httpapi

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// syncSetup logs in as admin: pushing catalog seeds needs admin rights.
func syncSetup(t *testing.T) (http.Handler, string) {
	t.Helper()
	handler, _ := newTestAPI(t)
	return handler, loginAs(t, handler, "admin")
}

func seedQrisOrder(t *testing.T, handler http.Handler) string {
	t.Helper()
	// staff session must be open for customer ordering
	open := `{"action_id":"sess-open","type":"session.open","payload":{"session_id":"s1","cash_account_id":"drawer","physical_amount_rp":0},"occurred_at":"2026-11-05T01:00:00Z"}`
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/staff/actions", strings.NewReader(open))
	req.Header.Set("Authorization", "Bearer "+syncedToken)
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("session.open = %d %s", w.Code, w.Body.String())
	}
	for i, b := range []string{
		`{"action_id":"c1","type":"catalog.upsert_category","payload":{"category_id":"C1","name":"Kopi","active":true,"version":0},"occurred_at":"2026-11-05T01:00:00Z"}`,
		`{"action_id":"w1","type":"catalog.upsert_work_group","payload":{"group_id":"bar","name":"Bar","active":true,"version":0},"occurred_at":"2026-11-05T01:00:00Z"}`,
		`{"action_id":"m1","type":"catalog.upsert_menu","payload":{"menu_id":"M1","category_id":"C1","work_group_id":"bar","name":"Es Kopi Susu","price_rp":22000,"active":true,"available":true,"version":0},"occurred_at":"2026-11-05T01:00:00Z"}`,
		`{"action_id":"t1","type":"table.upsert","payload":{"table_id":"t1","name":"Meja 1","code":"T1","active":true,"version":0},"occurred_at":"2026-11-05T01:00:00Z"}`,
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/staff/actions", strings.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+syncedToken)
		_ = i
		handler.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("seed action %d = %d %s", i, w.Code, w.Body.String())
		}
	}
	sw := httptest.NewRecorder()
	handler.ServeHTTP(sw, httptest.NewRequest(http.MethodPost, "/api/v1/customer/sessions", strings.NewReader(`{"table_id":"t1"}`)))
	cookie := sessionCookie(sw)
	order := `{"order_id":"o1","service_type":"dine_in","items":[{"item_id":"i1","menu_id":"M1","quantity":2,"notes":"","option_ids":[]}],"accepted_total_rp":44000}`
	ow := httptest.NewRecorder()
	oreq := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders", strings.NewReader(order))
	keyOrder(oreq)
	oreq.Header.Set("Cookie", cookie)
	oreq.Header.Set("X-CSRF-Token", customerCSRF(handler, cookie))
	handler.ServeHTTP(ow, oreq)
	if ow.Code != 201 {
		t.Fatalf("create order = %d %s", ow.Code, ow.Body.String())
	}
	var created struct {
		Data struct {
			Code string `json:"order_code"`
		} `json:"data"`
	}
	_ = json.Unmarshal(ow.Body.Bytes(), &created)
	syncedOrderCode = created.Data.Code
	syncedCookie = cookie
	return "o1"
}

var syncedOrderCode string
var syncedCookie string

var syncedToken string

func TestSyncPushWorkAndPullChanges(t *testing.T) {
	handler, token := syncSetup(t)
	syncedToken = token
	orderID := seedQrisOrder(t, handler)
	auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }

	// customer claims paid, cashier verifies -> order queued
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders/"+orderID+"/payment-claims", nil)
	req.Header.Set("Cookie", syncedCookie)
	req.Header.Set("X-CSRF-Token", customerCSRF(handler, syncedCookie))
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("claim = %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/staff/orders/"+orderID+"/verify-qris", strings.NewReader(`{"provider_reference":"ref-1","amount_rp":44000}`))
	auth(req)
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("verify = %d %s", w.Code, w.Body.String())
	}

	// push batch: production + delivery with dependency
	push := map[string]any{"actions": []map[string]any{
		{"action_id": "a1", "type": "work.record_production", "device_sequence": 1, "depends_on": []string{}, "occurred_at": "2026-11-05T02:00:00Z", "payload": map[string]any{"order_id": orderID, "group_id": "bar", "quantity_delta": 2, "expected_version": 1}},
		{"action_id": "a2", "type": "work.record_delivery", "device_sequence": 2, "depends_on": []string{"a1"}, "occurred_at": "2026-11-05T02:05:00Z", "payload": map[string]any{"order_id": orderID, "group_id": "bar", "expected_version": 2}},
		{"action_id": "a3", "type": "work.record_delivery", "device_sequence": 3, "depends_on": []string{"missing"}, "occurred_at": "2026-11-05T02:06:00Z", "payload": map[string]any{"order_id": orderID, "group_id": "bar", "expected_version": 3}},
		{"action_id": "a4", "type": "catalog.upsert_menu", "device_sequence": 4, "depends_on": []string{}, "occurred_at": "2026-11-05T02:07:00Z", "payload": map[string]any{"menu_id": "X", "category_id": "C1", "work_group_id": "bar", "name": "X", "price_rp": 1, "active": true, "version": 0}},
	}}
	body, _ := json.Marshal(push)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/push", bytes.NewReader(body))
	auth(req)
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("push = %d %s", w.Code, w.Body.String())
	}
	var out struct {
		Data struct {
			Results []struct {
				ActionID string `json:"action_id"`
				Outcome  string `json:"outcome"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range out.Data.Results {
		got[r.ActionID] = r.Outcome
	}
	if got["a1"] != "accepted" || got["a2"] != "accepted" {
		t.Fatalf("a1/a2 outcomes = %v", got)
	}
	if got["a3"] != "blocked_dependency" {
		t.Fatalf("a3 outcome = %v", got)
	}
	if got["a4"] != "rejected" {
		t.Fatalf("admin-online action via sync must be rejected: %v", got)
	}

	// pull changes with pagination
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sync/changes?limit=2", nil)
	auth(req)
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("changes = %d %s", w.Code, w.Body.String())
	}
	var page struct {
		Data struct {
			Epoch   string `json:"epoch"`
			Changes []struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			} `json:"changes"`
			NextCursor string `json:"next_cursor"`
			HasMore    bool   `json:"has_more"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Data.Changes) != 2 || !page.Data.HasMore {
		t.Fatalf("page1 len=%d has_more=%v", len(page.Data.Changes), page.Data.HasMore)
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sync/changes?limit=100&cursor="+page.Data.NextCursor, nil)
	auth(req)
	handler.ServeHTTP(w, req)
	var page2 struct {
		Data struct {
			Changes []struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			} `json:"changes"`
			HasMore bool `json:"has_more"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &page2); err != nil {
		t.Fatal(err)
	}
	types := map[string]bool{}
	for _, c := range page2.Data.Changes {
		types[c.Type] = true
	}
	// Orders and work progress are published in the same transaction as the write.
	if len(page2.Data.Changes) == 0 {
		t.Fatalf("tail page empty")
	}
	var feed struct {
		Data struct {
			Changes []struct {
				EntityType string `json:"entity_type"`
			} `json:"changes"`
		} `json:"data"`
	}
	fw := httptest.NewRecorder()
	freq := httptest.NewRequest(http.MethodGet, "/api/v1/sync/changes?limit=100", nil)
	auth(freq)
	handler.ServeHTTP(fw, freq)
	json.Unmarshal(fw.Body.Bytes(), &feed)
	seen := map[string]bool{}
	for _, c := range feed.Data.Changes {
		seen[c.EntityType] = true
	}
	if !seen["order"] || !seen["work"] {
		t.Fatalf("order and work changes must be published, saw %v", seen)
	}
	// An order change must carry everything a tablet needs to show the ticket.
	var full struct {
		Data struct {
			Changes []struct {
				Type string `json:"type"`
				Data struct {
					Code        string `json:"order_code"`
					ServiceType string `json:"service_type"`
					Items       []struct {
						Name        string `json:"name"`
						Quantity    int    `json:"quantity"`
						WorkGroupID string `json:"work_group_id"`
					} `json:"items"`
				} `json:"data"`
			} `json:"changes"`
		} `json:"data"`
	}
	ow := httptest.NewRecorder()
	oreq := httptest.NewRequest(http.MethodGet, "/api/v1/sync/changes?limit=100", nil)
	auth(oreq)
	handler.ServeHTTP(ow, oreq)
	json.Unmarshal(ow.Body.Bytes(), &full)
	richOrders := 0
	for _, c := range full.Data.Changes {
		if c.Type == "order.upsert" && c.Data.Code != "" && c.Data.ServiceType != "" && len(c.Data.Items) > 0 && c.Data.Items[0].WorkGroupID != "" {
			richOrders++
		}
	}
	if richOrders == 0 {
		t.Fatalf("order.upsert must carry code, service type and items: %s", ow.Body.String())
	}
	if page2.Data.HasMore {
		t.Fatal("has_more must be false on tail page")
	}

	// stale epoch cursor -> 409
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/sync/changes?cursor=deadbeef:3", nil)
	auth(req)
	handler.ServeHTTP(w, req)
	if w.Code != 409 {
		t.Fatalf("epoch mismatch = %d", w.Code)
	}

	// duplicate retry of accepted production must stay idempotent-safe
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sync/push", bytes.NewReader(body))
	auth(req)
	handler.ServeHTTP(w, req)
	var retry struct {
		Data struct {
			Results []struct {
				ActionID string `json:"action_id"`
				Outcome  string `json:"outcome"`
			} `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &retry); err != nil {
		t.Fatal(err)
	}
	for _, r := range retry.Data.Results {
		if r.ActionID == "a1" && r.Outcome == "accepted" {
			t.Fatalf("re-pushed same action a1 must not double-apply; outcome=%s", r.Outcome)
		}
	}
}

func TestSyncSSESignalsChange(t *testing.T) {
	handler, token := syncSetup(t)
	syncedToken = token
	auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	server := httptest.NewServer(handler)
	defer server.Close()
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/api/v1/staff/events", nil)
	auth(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content-type = %q", ct)
	}
	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(line, "ready") {
		t.Fatalf("ready event missing: %q err=%v", line, err)
	}
	// trigger a change through the same in-process store
	tw := httptest.NewRecorder()
	treq := httptest.NewRequest(http.MethodPost, "/api/v1/staff/actions", strings.NewReader(`{"action_id":"sse-1","type":"session.open","payload":{"session_id":"s-sse","cash_account_id":"drawer","physical_amount_rp":0},"occurred_at":"2026-11-05T01:00:00Z"}`))
	auth(treq)
	handler.ServeHTTP(tw, treq)
	if tw.Code != 200 {
		t.Fatalf("trigger = %d %s", tw.Code, tw.Body.String())
	}
	done := make(chan string, 1)
	gotEvent := false
	go func() {
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				done <- "err:" + err.Error()
				return
			}
			if strings.HasPrefix(line, "data:") && gotEvent {
				done <- line
				return
			}
			if strings.HasPrefix(line, "event:") {
				gotEvent = strings.Contains(line, "changes_available")
			}
		}
	}()
	select {
	case got := <-done:
		if !strings.Contains(got, "cursor") {
			t.Fatalf("unexpected signal: %q", got)
		}
	case <-time.After(8 * time.Second): // server polls every 3s
		t.Fatal("no changes_available within 8s")
	}
}

func TestWorkRules(t *testing.T) {
	handler, token := syncSetup(t)
	syncedToken = token
	orderID := seedQrisOrder(t, handler)
	auth := func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+token) }
	// not queued yet -> production conflict
	push := func(payload string) (string, string) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/sync/push", strings.NewReader(payload))
		auth(req)
		handler.ServeHTTP(w, req)
		var out struct {
			Data struct {
				Results []struct {
					ActionID string `json:"action_id"`
					Outcome  string `json:"outcome"`
					Code     string `json:"code"`
				} `json:"results"`
			} `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if len(out.Data.Results) == 0 {
			t.Fatalf("no results: %d %s", w.Code, w.Body.String())
		}
		return out.Data.Results[0].Outcome, out.Data.Results[0].Code
	}
	if out, _ := push(`{"actions":[{"action_id":"p0","type":"work.record_production","occurred_at":"2026-11-05T02:00:00Z","payload":{"order_id":"` + orderID + `","group_id":"bar","quantity_delta":1,"expected_version":1}}]}`); out != "conflict" {
		t.Fatalf("production before queue = %s", out)
	}
	// queue it
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/customer/orders/"+orderID+"/payment-claims", nil)
	req.Header.Set("Cookie", syncedCookie)
	req.Header.Set("X-CSRF-Token", customerCSRF(handler, syncedCookie))
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("claim = %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/staff/orders/"+orderID+"/verify-qris", strings.NewReader(`{"provider_reference":"ref-2","amount_rp":44000}`))
	auth(req)
	handler.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("verify = %d %s", w.Code, w.Body.String())
	}
	// over-produce rejected
	if out, code := push(`{"actions":[{"action_id":"p1","type":"work.record_production","occurred_at":"2026-11-05T02:00:00Z","payload":{"order_id":"` + orderID + `","group_id":"bar","quantity_delta":5,"expected_version":1}}]}`); out != "conflict" || code != "VERSION_CONFLICT" {
		t.Fatalf("overproduce = %s %s", out, code)
	}
	// produce 2, deliver, order completes
	push(`{"actions":[{"action_id":"p2","type":"work.record_production","occurred_at":"2026-11-05T02:01:00Z","payload":{"order_id":"` + orderID + `","group_id":"bar","quantity_delta":2,"expected_version":1}}]}`)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/staff/orders/"+syncedOrderCode, nil)
	auth(req)
	handler.ServeHTTP(w, req)
	var o struct {
		Data struct {
			Status  string `json:"order_status"`
			Version int64  `json:"version"`
		} `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &o)
	if o.Data.Status != "queued" {
		t.Fatalf("status after production = %s", o.Data.Status)
	}
	push(`{"actions":[{"action_id":"d1","type":"work.record_delivery","occurred_at":"2026-11-05T02:02:00Z","payload":{"order_id":"` + orderID + `","group_id":"bar","expected_version":2}}]}`)
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/v1/staff/orders/"+syncedOrderCode, nil)
	auth(req)
	handler.ServeHTTP(w, req)
	_ = json.Unmarshal(w.Body.Bytes(), &o)
	if o.Data.Status != "completed" {
		t.Fatalf("status after delivery = %s", o.Data.Status)
	}
}
