package httpapi

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/thekujie/server/internal/backup"
)

// NFR T080: with 10.000 orders in the store, hot reads stay under 200 ms p95
// and closing/reconciliation under 5 s, and the hot queries use an index.

const (
	datasetOrders   = 10000
	readBudgetP95   = 200 * time.Millisecond
	closingBudget   = 5 * time.Second
	datasetSession  = "qa-gate"
	datasetCustomer = "ds-customer"
)

func seedDataset(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`insert into customer_sessions(id,table_id,token_hash,expires_at) values('` + datasetCustomer + `','T1','\x00d5',now()+interval '1 day')`,
		// 9.700 finished, 200 queued, 100 waiting for verification; one queue number per queued order.
		`insert into orders(id,code,operational_session_id,customer_session_id,table_id,service_type,order_status,payment_status,queue_number,
			subtotal_rp,total_rp,paid_rp,remaining_due_rp,source,created_at,received_at,version)
		 select 'ds-'||g,'DS'||lpad(g::text,6,'0'),'` + datasetSession + `',case when g%10=0 then '` + datasetCustomer + `' end,'T1','dine_in',
			case when g<=9700 then 'completed' when g<=9900 then 'queued' else 'awaiting_verification' end,
			case when g<=9900 then 'paid' else 'claimed' end,
			case when g>9700 and g<=9900 then g-9700 end,
			22000,22000,case when g<=9900 then 22000 else 0 end,case when g<=9900 then 0 else 22000 end,'table',
			now()-make_interval(secs=>(10000-g)),now()-make_interval(secs=>(10000-g)),1
		 from generate_series(1,` + "10000" + `) g`,
		`insert into payments(id,order_id,method,status,amount_rp,receiving_account_key,provider_reference,verified_at,created_at,version)
		 select 'dp-'||g,'ds-'||g,case when g%2=0 then 'cash' else 'qris' end,'verified',22000,'',case when g%2=1 then 'REF'||g end,now(),now(),1
		 from generate_series(1,9900) g`,
		`insert into cash_ledger_entries(id,cash_account_id,operational_session_id,payment_id,direction,amount_rp,kind,reason,actor_id,actor_role,occurred_at)
		 select 'dl-'||g,'drawer','` + datasetSession + `','dp-'||g,'in',22000,'sale','x',(select id from staff_users limit 1),'cashier',now()-make_interval(secs=>(10000-g))
		 from generate_series(2,9900,2) g`,
		`analyze orders, payments, cash_ledger_entries`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("seed dataset: %v\n%s", err, q)
		}
	}
}

func p95(t *testing.T, name string, n int, call func() int) time.Duration {
	t.Helper()
	d := make([]time.Duration, n)
	for i := range d {
		start := time.Now()
		if code := call(); code != 200 {
			t.Fatalf("%s: status %d", name, code)
		}
		d[i] = time.Since(start)
	}
	sort.Slice(d, func(a, b int) bool { return d[a] < d[b] })
	got := d[n*95/100]
	t.Logf("%-28s p95 %v (max %v)", name, got, d[n-1])
	return got
}

func TestDataset10000OrdersReadsAndClosingWithinBudget(t *testing.T) {
	h, pool := newTestAPI(t)
	admin, cashier := loginAs(t, h, "admin"), loginAs(t, h, "cashier")
	qaSeed(t, h, admin)
	seedDataset(t, pool)

	get := func(path, token string) func() int {
		return func() int { return doRequest(t, h, http.MethodGet, path, token, "").Code }
	}
	for name, call := range map[string]func() int{
		"antrean queued":         get("/api/v1/staff/orders?status=queued", cashier),
		"antrean verifikasi":     get("/api/v1/staff/orders?status=awaiting_verification", cashier),
		"pesanan per kode":       get("/api/v1/staff/orders/DS005000", cashier),
		"riwayat kas halaman":    get("/api/v1/staff/cash-movements?limit=50", cashier),
		"closing-check":          get("/api/v1/staff/operational-sessions/"+datasetSession+"/closing-check", cashier),
		"riwayat sesi":           get("/api/v1/staff/operational-sessions", admin),
		"laporan sesi (history)": get("/api/v1/staff/history?session_id="+datasetSession, admin),
	} {
		if got := p95(t, name, 40, call); got > readBudgetP95 && !strings.HasPrefix(name, "laporan") && name != "closing-check" {
			t.Errorf("%s p95 %v > %v", name, got, readBudgetP95)
		} else if got > closingBudget {
			t.Errorf("%s p95 %v > %v", name, got, closingBudget)
		}
	}

	start := time.Now()
	before, err := backup.TakeSnapshot(context.Background(), pool)
	if err != nil || before.Counts["orders"] < datasetOrders {
		t.Fatalf("snapshot: %v %+v", err, before.Counts)
	}
	if took := time.Since(start); took > closingBudget {
		t.Errorf("rekonsiliasi snapshot %v > %v", took, closingBudget)
	}
	t.Logf("rekonsiliasi snapshot %v", time.Since(start))

	// Hot queries must not scan the whole table.
	for name, q := range map[string]string{
		"antrean":           `select * from orders where order_status='queued' order by queue_number nulls last, code`,
		"pesanan per kode":  `select * from orders where code='DS005000'`,
		"riwayat pelanggan": `select * from orders where customer_session_id='` + datasetCustomer + `' order by created_at desc, id limit 50`,
		"riwayat transaksi": `select * from orders where paid_rp>0 order by created_at desc, id limit 51`,
		"kas semua akun":    `select * from cash_ledger_entries order by occurred_at desc, id desc limit 51`,
		"kas per sesi":      `select * from cash_ledger_entries where operational_session_id='` + datasetSession + `' order by occurred_at, id`,
		"kas halaman":       `select * from cash_ledger_entries where cash_account_id='drawer' order by occurred_at, id limit 50`,
	} {
		rows, err := pool.Query(context.Background(), "explain "+q)
		if err != nil {
			t.Fatal(err)
		}
		var plan []string
		for rows.Next() {
			var line string
			rows.Scan(&line)
			plan = append(plan, line)
		}
		rows.Close()
		if text := strings.Join(plan, "\n"); strings.Contains(text, "Seq Scan on orders") || strings.Contains(text, "Seq Scan on cash_ledger") {
			t.Errorf("%s memindai seluruh tabel:\n%s", name, text)
		}
	}
}
