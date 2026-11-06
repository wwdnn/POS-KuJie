package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// QA gate T082 (sisi server): beban 50 kiriman pesanan / 2 detik dan
// 100 aksi sync / 30 detik, plus verifikasi di bawah beban.
// Di jalankan sebagai test biasa (bukan benchmark) supaya masuk gerbang CI
// dengan pass/fail eksplisit sesuai kriteria tasks.md.

func TestLoad50OrdersIn2Seconds(t *testing.T) {
	h, admin, cashier := qaFixture(t)
	menuID := qaMenuItem(t, h)
	price := qaPrice(t, h)
	// 50 meja terpisah: satu sesi pelanggan per meja (aturur satu pesanan aktif per sesi)
	for i := 0; i < 50; i++ {
		if code, body := qaAction(t, h, admin, "table.upsert", map[string]any{"table_id": fmt.Sprintf("TL%d", i), "name": fmt.Sprintf("Meja Beban %d", i), "code": fmt.Sprintf("LOAD%d", i), "active": true}); code != 200 {
			t.Fatalf("seed meja %d: %d %s", i, code, body)
		}
	}
	orderN := 0
	var mu sync.Mutex

	start := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			mu.Lock()
			orderN++
			n := orderN
			mu.Unlock()
			orderID, cust := qaCustomerOrderAt(t, h, fmt.Sprintf("TL%d", n%50), price, menuID)
			if orderID == "" {
				errs <- fmt.Errorf("order %d gagal dibuat", i)
				return
			}
			if code := qaClaim(t, h, cust, orderID); code != 200 {
				errs <- fmt.Errorf("claim %d: %d", i, code)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	elapsed := time.Since(start)
	for e := range errs {
		t.Error(e)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("50 pesanan + claim: %v > 2s", elapsed)
	}
	t.Logf("50 pesanan + claim selesai dalam %v", elapsed)

	// verifikasi satu pesanan tetap benar di bawah sisa beban
	orders := 0
	req := httptest.NewRequest("GET", "/api/v1/staff/orders?status=awaiting_verification", nil)
	req.Header.Set("Authorization", "Bearer "+cashier)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var list struct {
		Data struct {
			Items []struct {
				OrderID string `json:"order_id"`
			} `json:"items"`
		} `json:"data"`
	}
	json.Unmarshal(rec.Body.Bytes(), &list)
	orders = len(list.Data.Items)
	if orders < 50 {
		t.Fatalf("pesanan menunggu verifikasi: %d < 50", orders)
	}
}

func TestLoad100SyncIn30Seconds(t *testing.T) {
	h, admin, _ := qaFixture(t)
	menuID := qaMenuItem(t, h)
	price := qaPrice(t, h)
	orderID, cust := qaCustomerOrder(t, h, price, menuID)
	if code := qaClaim(t, h, cust, orderID); code != 200 {
		t.Fatalf("claim: %d", code)
	}
	if code, body := qaVerify(t, h, admin, orderID, "LOAD-SYNC-1", price); code != 200 {
		t.Fatalf("verify: %d %s", code, body)
	}

	start := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			action := map[string]any{
				"action_id":       fmt.Sprintf("load-%d", i),
				"type":            "order.record_issue",
				"device_sequence": i + 1,
				"occurred_at":     time.Now().UTC().Format(time.RFC3339),
				"payload":         map[string]any{"order_id": orderID, "note": "beban uji"},
			}
			body, _ := json.Marshal(map[string]any{"actions": []any{action}})
			req := httptest.NewRequest("POST", "/api/v1/sync/push", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+admin)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != 200 {
				errs <- fmt.Errorf("sync %d: %d %s", i, rec.Code, rec.Body.String())
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	elapsed := time.Since(start)
	for e := range errs {
		t.Error(e)
	}
	if elapsed > 30*time.Second {
		t.Fatalf("100 sync: %v > 30s", elapsed)
	}
	t.Logf("100 sync selesai dalam %v", elapsed)
}
