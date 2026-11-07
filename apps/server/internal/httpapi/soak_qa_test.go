package httpapi

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// NFR T080 soak: SOAK_DURATION=8h go test -run Soak -timeout 9h ./internal/httpapi
// Skipped without SOAK_DURATION so the normal gate stays fast. Workers run the
// order, claim, verify cycle against the real router until the clock ends,
// then money, queue and memory invariants are checked.
func TestSoakOrderCycleKeepsInvariants(t *testing.T) {
	raw := os.Getenv("SOAK_DURATION")
	if raw == "" {
		t.Skip("SOAK_DURATION not set")
	}
	duration, err := time.ParseDuration(raw)
	if err != nil {
		t.Fatal(err)
	}
	h, pool := newTestAPI(t)
	admin := loginAs(t, h, "admin")
	qaSeed(t, h, admin)
	menuID, price := qaMenuItem(t, h), qaPrice(t, h)

	const workers = 8
	for i := 0; i < workers; i++ {
		if code, body := qaAction(t, h, admin, "table.upsert", map[string]any{"table_id": fmt.Sprintf("SK%d", i), "name": fmt.Sprintf("Meja Soak %d", i), "code": fmt.Sprintf("SOAK%d", i), "active": true}); code != 200 {
			t.Fatalf("seed meja: %d %s", code, body)
		}
	}
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	var done, failed atomic.Int64
	var wg sync.WaitGroup
	deadline := time.Now().Add(duration)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for n := 0; time.Now().Before(deadline); n++ {
				orderID, cust := qaCustomerOrderAt(t, h, fmt.Sprintf("SK%d", w), price, menuID)
				ref := fmt.Sprintf("SOAK-%d-%d", w, n)
				if orderID == "" || qaClaim(t, h, cust, orderID) != 200 {
					failed.Add(1)
					continue
				}
				if code, _ := qaVerify(t, h, admin, orderID, ref, price); code != 200 {
					failed.Add(1)
					continue
				}
				done.Add(1)
			}
		}(w)
	}
	wg.Wait()
	t.Logf("soak %v: %d siklus, %d gagal", duration, done.Load(), failed.Load())
	if failed.Load() != 0 {
		t.Errorf("%d siklus gagal", failed.Load())
	}

	ctx := context.Background()
	var queued, verified, dupQueue int64
	var paid, payments int64
	pool.QueryRow(ctx, `select count(*) from orders where order_status='queued'`).Scan(&queued)
	pool.QueryRow(ctx, `select count(*) from payments where status='verified'`).Scan(&verified)
	pool.QueryRow(ctx, `select coalesce(sum(paid_rp),0) from orders`).Scan(&paid)
	pool.QueryRow(ctx, `select coalesce(sum(amount_rp),0) from payments where status='verified'`).Scan(&payments)
	pool.QueryRow(ctx, `select count(*) from (select queue_number from orders where queue_number is not null group by operational_session_id, queue_number having count(*)>1) d`).Scan(&dupQueue)
	if queued != done.Load() || verified != done.Load() {
		t.Errorf("antrean %d, verifikasi %d, siklus selesai %d", queued, verified, done.Load())
	}
	if paid != payments {
		t.Errorf("orders.paid_rp %d != payments %d", paid, payments)
	}
	if dupQueue != 0 {
		t.Errorf("nomor antrean ganda: %d", dupQueue)
	}

	var after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&after)
	if after.HeapAlloc > 3*before.HeapAlloc+64<<20 {
		t.Errorf("heap tumbuh %d -> %d byte", before.HeapAlloc, after.HeapAlloc)
	}
	if stat := pool.Stat(); stat.AcquiredConns() != 0 {
		t.Errorf("koneksi bocor: %d", stat.AcquiredConns())
	}
}
