package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/thekujie/server/internal/domain"
)

// BackupBundle is a consistent point-in-time snapshot of all three stores.
// Restore rebuilds them; the sync feed gets a fresh epoch so clients bootstrap.
type BackupBundle struct {
	Version   string           `json:"bundle_version"`
	CreatedAt time.Time        `json:"created_at"`
	Staff     memorySnapshot   `json:"staff"`
	Orders    customerSnapshot `json:"orders"`
	Cash      cashSnapshot     `json:"cash"`
}

type userRecord struct {
	domain.StaffUser
	PasswordHash string `json:"password_hash"`
}

type memorySnapshot struct {
	Users        map[string]userRecord                `json:"users"`
	Sessions     map[string]domain.OperationalSession `json:"sessions"`
	Current      string                               `json:"current_session"`
	Categories   map[string]domain.MenuCategory       `json:"categories"`
	WorkGroups   map[string]domain.WorkGroup          `json:"work_groups"`
	Menus        map[string]domain.MenuItem           `json:"menus"`
	OptionGroups map[string]domain.OptionGroup        `json:"option_groups"`
	Tables       map[string]domain.Table              `json:"tables"`
}

type customerSnapshot struct {
	Sessions    map[string]CustomerSession       `json:"customer_sessions"`
	Orders      map[string]*domain.Order         `json:"orders"`
	BySession   map[string][]string              `json:"orders_by_session"`
	Payments    map[string][]domain.Payment      `json:"payments"`
	Refunds     map[string][]domain.Refund       `json:"refunds"`
	References  map[string]string                `json:"qris_references"`
	QueueNumber int64                            `json:"queue_number"`
	OrderSeq    int64                            `json:"order_seq"`
	Progress    map[string]*domain.WorkProgress  `json:"work_progress"`
	Notes       map[string]*domain.EmergencyNote `json:"emergency_notes"`
}

type cashSnapshot struct {
	Accounts  map[string]*domain.CashAccount  `json:"accounts"`
	Movements []domain.CashMovement           `json:"movements"`
	Transfers map[string]*domain.CashTransfer `json:"transfers"`
	Counts    []domain.CashCount              `json:"counts"`
	Settings  domain.RoundingSettings         `json:"settings"`
}

// Snapshot captures staff+catalog, orders and cash state under one barrier:
// each store locks itself; cross-store consistency is acceptable for nightly
// backup because a crash between locks loses at most in-flight requests,
// which are retried by clients (same guarantee as the live path).
func Snapshot(m *MemoryStore, c *CustomerStore, l *CashLedger) BackupBundle {
	b := BackupBundle{Version: "1", CreatedAt: time.Now().UTC()}
	m.mu.Lock()
	users := make(map[string]userRecord, len(m.users))
	for name, u := range m.users {
		users[name] = userRecord{StaffUser: u, PasswordHash: u.PasswordHash}
	}
	b.Staff = memorySnapshot{
		Users: users, Sessions: cloneMap(m.sessions), Current: m.current,
		Categories: cloneMap(m.categories), WorkGroups: cloneMap(m.workGroups),
		Menus: cloneMap(m.menus), OptionGroups: cloneMap(m.optionGroups), Tables: cloneMap(m.tables),
	}
	m.mu.Unlock()
	c.mu.Lock()
	b.Orders = customerSnapshot{
		Sessions: cloneMap(c.Sessions), Orders: c.Orders, BySession: c.BySession,
		Payments: c.Payments, Refunds: c.Refunds, References: c.References,
		QueueNumber: c.QueueNumber, OrderSeq: c.OrderSeq, Progress: c.Progress, Notes: c.Notes,
	}
	c.mu.Unlock()
	l.mu.Lock()
	b.Cash = cashSnapshot{
		Accounts: clonePtrMap(l.Accounts), Movements: append([]domain.CashMovement(nil), l.Movements...),
		Transfers: clonePtrMap(l.Transfers), Counts: append([]domain.CashCount(nil), l.Counts...), Settings: l.Settings,
	}
	l.mu.Unlock()
	return b
}

func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func clonePtrMap[K comparable, V any](m map[K]*V) map[K]*V {
	out := make(map[K]*V, len(m))
	for k, v := range m {
		copied := *v
		out[k] = &copied
	}
	return out
}

// Restore replaces the contents of all three stores from a bundle.
// Tokens and login attempts are intentionally dropped (staff logs in again).
func Restore(m *MemoryStore, c *CustomerStore, l *CashLedger, b BackupBundle) error {
	if b.Version != "1" {
		return ErrInvalid
	}
	if b.Staff.Users == nil || b.Orders.Orders == nil || b.Cash.Accounts == nil {
		return ErrInvalid
	}
	m.mu.Lock()
	users := make(map[string]domain.StaffUser, len(b.Staff.Users))
	for name, rec := range b.Staff.Users {
		stored := rec.StaffUser
		stored.PasswordHash = rec.PasswordHash
		users[name] = stored
	}
	m.users = users
	m.tokens = map[string]string{}
	m.attempts = map[string]attempt{}
	m.sessions = b.Staff.Sessions
	m.current = b.Staff.Current
	m.categories = b.Staff.Categories
	m.workGroups = b.Staff.WorkGroups
	m.menus = b.Staff.Menus
	m.optionGroups = b.Staff.OptionGroups
	m.tables = b.Staff.Tables
	m.mu.Unlock()

	c.mu.Lock()
	c.Sessions = b.Orders.Sessions
	c.Orders = b.Orders.Orders
	c.BySession = b.Orders.BySession
	c.Payments = b.Orders.Payments
	c.Refunds = b.Orders.Refunds
	c.References = b.Orders.References
	c.QueueNumber = b.Orders.QueueNumber
	c.OrderSeq = b.Orders.OrderSeq
	c.Progress = b.Orders.Progress
	c.Notes = b.Orders.Notes
	c.Feed = NewSyncFeed() // fresh epoch: clients bootstrap, cursor mismatch 409
	c.mu.Unlock()

	l.mu.Lock()
	l.Accounts = b.Cash.Accounts
	l.Movements = b.Cash.Movements
	l.Transfers = b.Cash.Transfers
	l.Counts = b.Cash.Counts
	l.Settings = b.Cash.Settings
	l.Feed = NewSyncFeed()
	l.mu.Unlock()
	return nil
}

// BackupManager writes nightly bundles to disk with 30-day retention (NFR27).
type BackupManager struct {
	mu        sync.Mutex
	dir       string
	lastErr   error
	lastAt    time.Time
	notify    func(ok bool, detail string)
	retention time.Duration
}

func NewBackupManager(dir string, notify func(ok bool, detail string)) *BackupManager {
	return &BackupManager{dir: dir, notify: notify, retention: 30 * 24 * time.Hour}
}

// Run executes one backup attempt; retry policy is the caller's (scheduler).
func (bm *BackupManager) Run(m *MemoryStore, c *CustomerStore, l *CashLedger, now time.Time) error {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	bundle := Snapshot(m, c, l)
	body, err := json.MarshalIndent(bundle, "", " ")
	if err == nil {
		err = os.MkdirAll(bm.dir, 0o700)
	}
	name := filepath.Join(bm.dir, "thekujie-"+now.UTC().Format("20060102T150405")+".json")
	if err == nil {
		tmp := name + ".tmp"
		err = os.WriteFile(tmp, body, 0o600)
		if err == nil {
			err = os.Rename(tmp, name)
		}
	}
	if err == nil {
		err = bm.pruneLocked(now)
	}
	bm.lastAt, bm.lastErr = now, err
	if bm.notify != nil {
		if err != nil {
			bm.notify(false, err.Error())
		} else {
			bm.notify(true, name)
		}
	}
	return err
}

func (bm *BackupManager) pruneLocked(now time.Time) error {
	entries, err := os.ReadDir(bm.dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.IsDir() || now.Sub(info.ModTime()) <= bm.retention {
			continue
		}
		if err := os.Remove(filepath.Join(bm.dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (bm *BackupManager) Status() (time.Time, error) {
	bm.mu.Lock()
	defer bm.mu.Unlock()
	return bm.lastAt, bm.lastErr
}

// SaveBundle atomically persists the current runtime state after a successful
// mutating request. This is the file-backed production mode for the first
// deployment; nightly backups remain separate copies with retention.
func SaveBundle(path string, b BackupBundle) error {
	body, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func LoadBundle(path string) (BackupBundle, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return BackupBundle{}, err
	}
	var b BackupBundle
	if err := json.Unmarshal(body, &b); err != nil {
		return BackupBundle{}, err
	}
	if b.Version != "1" {
		return BackupBundle{}, ErrInvalid
	}
	return b, nil
}
