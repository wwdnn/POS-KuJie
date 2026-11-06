package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thekujie/server/internal/domain"
)

func TestBackupRoundTripAndFreshCursorEpoch(t *testing.T) {
	m := NewMemory()
	c := NewCustomerStore()
	l := NewCashLedger()
	ctx := context.Background()
	if err := m.AddUser(ctx, domain.StaffUser{ID: "u1", Username: "admin", Role: domain.Admin, PasswordHash: "hash", Active: true}); err != nil {
		t.Fatal(err)
	}
	m.sessions["s1"] = domain.OperationalSession{ID: "s1", Status: domain.Closed, Version: 2}
	c.Orders["o1"] = &domain.Order{ID: "o1", Code: "P-00001", OperationalSessionID: "s1", Status: domain.OrderCompleted, Version: 3}
	c.OrderSeq = 1
	c.Feed.Append("order.upsert", "o1", 3, c.Orders["o1"])
	oldEpoch := c.Feed.Epoch()
	l.Accounts["drawer"].BalanceRp = 125000
	l.Movements = append(l.Movements, domain.CashMovement{ID: "m1", AccountID: "drawer", AmountRp: 25000})

	bundle := Snapshot(m, c, l)
	body, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	var decoded BackupBundle
	if err := json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}

	m2, c2, l2 := NewMemory(), NewCustomerStore(), NewCashLedger()
	if err := Restore(m2, c2, l2, decoded); err != nil {
		t.Fatal(err)
	}
	if c2.Orders["o1"].Code != "P-00001" || l2.Accounts["drawer"].BalanceRp != 125000 {
		t.Fatalf("restore mismatch: order=%v balance=%d", c2.Orders["o1"], l2.Accounts["drawer"].BalanceRp)
	}
	if c2.Feed.Epoch() == oldEpoch {
		t.Fatal("restore must issue a fresh sync epoch")
	}
	if _, err := m2.SessionByID(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := m2.UserByToken(ctx, "old-token"); err == nil {
		t.Fatal("tokens must not survive restore")
	}
}

func TestBackupAtomicFileAndRetention(t *testing.T) {
	dir := t.TempDir()
	bm := NewBackupManager(dir, nil)
	m, c, l := NewMemory(), NewCustomerStore(), NewCashLedger()
	now := time.Date(2026, 11, 5, 17, 0, 0, 0, time.UTC)
	old := filepath.Join(dir, "thekujie-old.json")
	if err := os.WriteFile(old, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldAt := now.Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(old, oldAt, oldAt); err != nil {
		t.Fatal(err)
	}
	if err := bm.Run(m, c, l, now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("old backup was not pruned: %v", err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "thekujie-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("backup files=%v err=%v", files, err)
	}
	if tmp, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(tmp) != 0 {
		t.Fatalf("temporary files remain: %v", tmp)
	}
}
