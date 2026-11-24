package postgres

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/thekujie/server/db"
)

func TestMigrateCreatesSchemaOnce(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	pool, err := Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatalf("second migrate must be idempotent: %v", err)
	}

	var migrations int
	if err := pool.QueryRow(context.Background(), "select count(*) from schema_migrations").Scan(&migrations); err != nil {
		t.Fatal(err)
	}
	files, _ := fs.Glob(db.Files, "migrations/*.sql")
	if migrations != len(files) {
		t.Fatalf("migrations=%d", migrations)
	}

	for _, table := range []string{
		"media_objects", "staff_users", "staff_sessions", "operational_sessions", "customer_sessions",
		"menu_items", "orders", "payments", "work_requirements", "cash_ledger_entries",
		"refunds", "print_jobs", "print_attempts", "processed_actions", "change_log", "outbox_jobs",
	} {
		var exists bool
		if err := pool.QueryRow(context.Background(), "select to_regclass($1) is not null", "public."+table).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Errorf("table %s does not exist", table)
		}
	}
}

func TestHotOrderQueryUsesIndex(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	pool, err := Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if _, err := pool.Exec(ctx, "set enable_seqscan=off"); err != nil {
		t.Fatal(err)
	}
	var plan string
	if err := pool.QueryRow(ctx, `explain (format text) select id from orders
		where operational_session_id='session-1' and order_status='received'
		order by received_at,id limit 50`).Scan(&plan); err != nil {
		t.Fatal(err)
	}
	if plan == "" {
		t.Fatal("query plan is empty")
	}
	rows, err := pool.Query(ctx, `explain (format text) select id from orders
		where operational_session_id='session-1' and order_status='received'
		order by received_at,id limit 50`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	used := false
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(line, "orders_active_idx") {
			used = true
		}
	}
	if !used {
		t.Fatal("hot order query does not use orders_active_idx")
	}
}

func TestSchemaEnforcesCriticalUniqueness(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	pool, err := Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `insert into cash_accounts(id,name,kind) values ('drawer','Drawer','drawer')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `insert into operational_sessions
		(id,status,cash_account_id,physical_amount_rp,opened_at,version)
		values ('session-1','active_accepting','drawer',0,now(),1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `insert into operational_sessions
		(id,status,cash_account_id,physical_amount_rp,opened_at,version)
		values ('session-2','stopped_accepting','drawer',0,now(),1)`); err == nil {
		t.Fatal("second active operational session must be rejected")
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `insert into processed_actions
		(scope_type,scope_id,action_id,request_hash,actor_id,outcome,response,change_position)
		values ('device','device-1','action-1','hash','staff-1','accepted','{}',1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `insert into processed_actions
		(scope_type,scope_id,action_id,request_hash,actor_id,outcome,response,change_position)
		values ('device','device-1','action-1','hash','staff-1','accepted','{}',2)`); err == nil {
		t.Fatal("duplicate scoped action must be rejected")
	}
}
