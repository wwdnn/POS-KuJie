package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

type Config struct {
	Environment string
	Port        string
	DatabaseURL string
	MetricsPort string
	StoreDriver string
	MediaDir    string
	// BindHost is empty in development (all interfaces); production sets 127.0.0.1 behind Caddy.
	BindHost string
	// PublicBaseURL is the origin printed in table QR codes (no trailing slash). Required in production.
	PublicBaseURL string
}

// ParsePublicBase accepts "" or an http(s) origin without userinfo, query, fragment or path.
func ParsePublicBase(raw string) (string, error) {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", fmt.Errorf("PUBLIC_BASE_URL must be an http(s) origin like https://kafe.example.com, got %q", raw)
	}
	return u.Scheme + "://" + u.Host, nil
}

func Load() (Config, error) {
	cfg := Config{
		Environment: valueOrDefault("APP_ENV", "development"),
		Port:        valueOrDefault("PORT", "8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		MetricsPort: valueOrDefault("METRICS_PORT", "9090"),
		StoreDriver: valueOrDefault("STORE_DRIVER", "memory"),
		MediaDir:    valueOrDefault("MEDIA_DIR", "./data/media"),
		BindHost:    os.Getenv("BIND_HOST"),
	}
	base, err := ParsePublicBase(os.Getenv("PUBLIC_BASE_URL"))
	if err != nil {
		return Config{}, err
	}
	cfg.PublicBaseURL = base
	if cfg.StoreDriver != "memory" {
		return Config{}, fmt.Errorf("unsupported STORE_DRIVER %q", cfg.StoreDriver)
	}
	if cfg.Environment == "production" {
		if cfg.DatabaseURL == "" {
			return Config{}, fmt.Errorf("DATABASE_URL is required in production")
		}
		if cfg.PublicBaseURL == "" {
			return Config{}, fmt.Errorf("PUBLIC_BASE_URL is required in production (printed table QR must not depend on the Host header)")
		}
		if os.Getenv("DEV_SEED") == "1" {
			return Config{}, fmt.Errorf("DEV_SEED is forbidden in production")
		}
	}
	return cfg, nil
}

func valueOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
