package test

import (
	"github.com/thekujie/server/internal/config"
	"strings"
	"testing"
)

// lama: TestP7BackupEndpointIsExplicitlyUnsupported + TestReadyzChecksExternalDependency (ok side)
func TestBackupEndpointIsExplicitlyUnsupported(t *testing.T) {
	app := newApp(t)
	admin, cashier := loginAsBoth(t, app)
	if code, b := do(t, app, "POST", "/api/v1/admin/backups", cashier, ""); code != 403 || !strings.Contains(b, "Hanya admin dapat menjalankan backup.") {
		t.Fatalf("cashier backup = %d %s", code, b)
	}
	if code, b := do(t, app, "POST", "/api/v1/admin/backups", admin, ""); code != 501 || !strings.Contains(b, "BACKUP_UNSUPPORTED") {
		t.Fatalf("admin backup = %d %s", code, b)
	}
	if code, _ := do(t, app, "POST", "/api/v1/admin/backups", "", ""); code != 401 {
		t.Fatalf("anonymous backup = %d", code)
	}
}

func TestReadyzIsOpenAndReportsReady(t *testing.T) {
	app := newApp(t)
	if code, b := do(t, app, "GET", "/readyz", "", ""); code != 200 || !strings.Contains(b, `"status":"ready"`) {
		t.Fatalf("readyz = %d %s", code, b)
	}
}

func TestOperationsStatusIsAdminOnly(t *testing.T) {
	app := newApp(t)
	admin, cashier := loginAsBoth(t, app)
	if code, b := do(t, app, "GET", "/api/v1/admin/operations/status", cashier, ""); code != 403 || !strings.Contains(b, "Hanya admin dapat melihat rincian operasi.") {
		t.Fatalf("cashier status = %d %s", code, b)
	}
	code, b := do(t, app, "GET", "/api/v1/admin/operations/status", admin, "")
	if code != 200 || !strings.Contains(b, `"managed_externally":true`) || !strings.Contains(b, `"integrations"`) || !strings.Contains(b, `"exported_sessions"`) {
		t.Fatalf("admin status = %d %s", code, b)
	}
}

// lama: TestReadyzChecksExternalDependency — a dead database is 503 NOT_READY, not a crash.
func TestReadyzFailsWhenDatabaseIsDown(t *testing.T) {
	newApp(t)
	dead := config.NewDatabase(viperConfig, log)
	sqlDB, _ := dead.DB()
	sqlDB.Close()
	app := config.NewFiber(viperConfig)
	config.Bootstrap(&config.BootstrapConfig{DB: dead, App: app, Log: log, Validate: config.NewValidator(viperConfig), Config: viperConfig})
	if code, b := do(t, app, "GET", "/readyz", "", ""); code != 503 || !strings.Contains(b, "NOT_READY") || !strings.Contains(b, "Penyimpanan tidak tersedia.") {
		t.Fatalf("readyz = %d %s", code, b)
	}
}
