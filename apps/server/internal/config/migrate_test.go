package config

import (
	"io/fs"
	"os"
	"testing"

	"github.com/thekujie/server/db"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Runs against a database the old runner already migrated (thekujie_test):
// same checksums must pass and nothing is re-applied.
func TestMigrateIsCompatibleAndIdempotent(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	gdb, err := gorm.Open(postgres.Open(url), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(gdb); err != nil {
			t.Fatalf("migrate run %d: %v", i, err)
		}
	}
	files, _ := fs.Glob(db.Files, "migrations/*.sql")
	var n int
	if err := gdb.Raw("select count(*) from schema_migrations").Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != len(files) {
		t.Fatalf("applied=%d files=%d", n, len(files))
	}
}
