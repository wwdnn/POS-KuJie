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

func TestPublicBaseURL(t *testing.T) {
	for _, bad := range []string{"kafe.example.com", "ftp://x.com", "https://", "https://u:p@x.com", "https://x.com/a", "https://x.com?q=1", "javascript:alert(1)"} {
		if _, err := ParsePublicBase(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if got, err := ParsePublicBase(" https://Kafe.example.com/ "); err != nil || got != "https://Kafe.example.com" {
		t.Fatalf("got %q %v", got, err)
	}
	t.Setenv("APP_ENV", "production")

	t.Setenv("DATABASE_URL", "postgres://localhost/x")
	t.Setenv("DEV_SEED", "")
	t.Setenv("PUBLIC_BASE_URL", "")
	if _, err := Load(); err == nil {
		t.Fatal("production without PUBLIC_BASE_URL must fail")
	}
	t.Setenv("PUBLIC_BASE_URL", "https://kafe.example.com")
	if c, err := Load(); err != nil || c.PublicBaseURL != "https://kafe.example.com" {
		t.Fatalf("%v %v", c, err)
	}
	t.Setenv("PUBLIC_BASE_URL", "nope")
	t.Setenv("APP_ENV", "development")
	if _, err := Load(); err == nil {
		t.Fatal("bad PUBLIC_BASE_URL must fail in dev too")
	}
}
