package postgres

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestParsePoolConfigAppliesBoundedDefaults(t *testing.T) {
	cfg, err := ParsePoolConfig("postgres://user:pass@localhost/thekujie")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns != 20 {
		t.Fatalf("MaxConns=%d", cfg.MaxConns)
	}
	if cfg.MinConns != 2 {
		t.Fatalf("MinConns=%d", cfg.MinConns)
	}
	if cfg.MaxConnLifetime != time.Hour {
		t.Fatalf("MaxConnLifetime=%s", cfg.MaxConnLifetime)
	}
	if cfg.MaxConnIdleTime != 15*time.Minute {
		t.Fatalf("MaxConnIdleTime=%s", cfg.MaxConnIdleTime)
	}
}

func TestParsePoolConfigRejectsInvalidURL(t *testing.T) {
	if _, err := ParsePoolConfig("://bad"); err == nil {
		t.Fatal("invalid database URL must fail")
	}
}

func TestOpenConnectsAndPings(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL is not configured")
	}
	pool, err := Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
}
