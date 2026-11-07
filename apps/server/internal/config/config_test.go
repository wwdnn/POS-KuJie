package config

import "testing"

func TestProductionRequiresDatabaseURL(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DEV_SEED", "")
	if _, err := Load(); err == nil {
		t.Fatal("production config without DATABASE_URL must fail")
	}
}

func TestProductionRejectsDevelopmentSeed(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("DATABASE_URL", "postgres://localhost/thekujie")
	t.Setenv("DEV_SEED", "1")
	if _, err := Load(); err == nil {
		t.Fatal("production config with DEV_SEED must fail")
	}
}

func TestDevelopmentAllowsMemoryWithoutDatabase(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DEV_SEED", "1")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Environment != "development" {
		t.Fatalf("environment=%q", cfg.Environment)
	}
}
