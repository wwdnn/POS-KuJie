package config

import (
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/spf13/viper"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func testDB(t *testing.T) *gorm.DB {
	t.Helper()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	gdb, err := gorm.Open(postgres.Open(url), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(gdb); err != nil {
		t.Fatal(err)
	}
	return gdb
}

// lama: TestMigrateCreatesSchemaOnce (table half; the count half is TestMigrateIsCompatibleAndIdempotent)
func TestMigrateCreatesCoreTables(t *testing.T) {
	gdb := testDB(t)
	for _, table := range []string{
		"media_objects", "staff_users", "staff_sessions", "operational_sessions", "customer_sessions",
		"menu_items", "orders", "payments", "work_requirements", "cash_ledger_entries",
		"refunds", "print_jobs", "print_attempts", "processed_actions", "change_log", "outbox_jobs",
	} {
		var exists bool
		if err := gdb.Raw("select to_regclass(?) is not null", "public."+table).Scan(&exists).Error; err != nil {
			t.Fatal(err)
		}
		if !exists {
			t.Errorf("table %s does not exist", table)
		}
	}
}

// lama: TestHotOrderQueryUsesIndex
func TestHotOrderQueryUsesIndex(t *testing.T) {
	gdb := testDB(t)
	err := gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("set local enable_seqscan=off").Error; err != nil {
			return err
		}
		var lines []string
		if err := tx.Raw(`explain (format text) select id from orders
		where operational_session_id='session-1' and order_status='received'
		order by received_at,id limit 50`).Scan(&lines).Error; err != nil {
			return err
		}
		if len(lines) == 0 {
			t.Fatal("query plan is empty")
		}
		if !strings.Contains(strings.Join(lines, "\n"), "orders_active_idx") {
			t.Fatal("hot order query does not use orders_active_idx")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// lama: TestSchemaEnforcesCriticalUniqueness. Each insert runs in a savepoint so a rejected one keeps the tx usable.
func TestSchemaEnforcesCriticalUniqueness(t *testing.T) {
	gdb := testDB(t)
	rollback := errors.New("rollback")
	err := gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("truncate cash_accounts, operational_sessions, processed_actions cascade").Error; err != nil {
			return err
		}
		must := func(q string) {
			t.Helper()
			if err := tx.Exec(q).Error; err != nil {
				t.Fatal(err)
			}
		}
		rejected := func(q string) bool {
			tx.Exec("savepoint s")
			err := tx.Exec(q).Error
			tx.Exec("rollback to savepoint s")
			return err != nil
		}
		must(`insert into cash_accounts(id,name,kind) values ('drawer','Drawer','drawer')`)
		must(`insert into operational_sessions (id,status,cash_account_id,physical_amount_rp,opened_at,version)
			values ('session-1','active_accepting','drawer',0,now(),1)`)
		if !rejected(`insert into operational_sessions (id,status,cash_account_id,physical_amount_rp,opened_at,version)
			values ('session-2','stopped_accepting','drawer',0,now(),1)`) {
			t.Error("second active operational session must be rejected")
		}
		must(`insert into processed_actions (scope_type,scope_id,action_id,request_hash,actor_id,outcome,response,change_position)
			values ('device','device-1','action-1','hash','staff-1','accepted','{}',1)`)
		if !rejected(`insert into processed_actions (scope_type,scope_id,action_id,request_hash,actor_id,outcome,response,change_position)
			values ('device','device-1','action-1','hash','staff-1','accepted','{}',2)`) {
			t.Error("duplicate scoped action must be rejected")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
}

// lama: TestTransactionRunnerCommits + TestTransactionRunnerRollsBackError (gorm Transaction is the runner now)
func TestTransactionCommitsAndRollsBack(t *testing.T) {
	gdb := testDB(t)
	defer gdb.Exec("delete from outbox_jobs where id in ('tx-commit','tx-rollback')")
	if err := gdb.Transaction(func(tx *gorm.DB) error {
		return tx.Exec(`insert into outbox_jobs(id,kind,payload) values('tx-commit','test','{}')`).Error
	}); err != nil {
		t.Fatal(err)
	}
	var n int
	gdb.Raw("select count(*) from outbox_jobs where id='tx-commit'").Scan(&n)
	if n != 1 {
		t.Fatalf("count=%d", n)
	}
	want := errors.New("stop")
	err := gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`insert into outbox_jobs(id,kind,payload) values('tx-rollback','test','{}')`).Error; err != nil {
			return err
		}
		return want
	})
	if !errors.Is(err, want) {
		t.Fatalf("error=%v", err)
	}
	gdb.Raw("select count(*) from outbox_jobs where id='tx-rollback'").Scan(&n)
	if n != 0 {
		t.Fatalf("count=%d", n)
	}
}

func poolViper(url string) *viper.Viper {
	v := viper.New()
	v.Set("database.url", url)
	return v
}

// lama: TestOpenConnectsAndPings + TestParsePoolConfigAppliesBoundedDefaults.
// Deliberate change: idle now equals max (20), the old floor was min 2. Idle is observed, not read from config.
func TestNewDatabasePoolBounds(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	gdb := NewDatabase(poolViper(url), logrus.New())
	sqlDB, err := gdb.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	if got := sqlDB.Stats().MaxOpenConnections; got != 20 {
		t.Fatalf("MaxOpenConnections=%d", got)
	}
	conns := make([]*sql.Conn, 0, 20)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := sqlDB.Conn(t.Context())
			if err != nil {
				t.Error(err)
				return
			}
			c.PingContext(t.Context())
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}()
	}
	wg.Wait()
	for _, c := range conns {
		c.Close()
	}
	time.Sleep(50 * time.Millisecond)
	if got := sqlDB.Stats().Idle; got != 20 {
		t.Fatalf("idle=%d want 20 (idle equals max)", got)
	}
}

// lama: TestParsePoolConfigRejectsInvalidURL (NewDatabase logs fatal; ExitFunc turns that into a panic)
func TestNewDatabaseRejectsInvalidURL(t *testing.T) {
	log := logrus.New()
	log.Out = os.Stderr
	log.ExitFunc = func(int) { panic("exit") }
	defer func() {
		if recover() == nil {
			t.Fatal("invalid database URL must fail")
		}
	}()
	NewDatabase(poolViper("://bad"), log)
}
