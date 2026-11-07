package config

import (
	"fmt"
	"os"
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
	if cfg.StoreDriver != "memory" {
		return Config{}, fmt.Errorf("unsupported STORE_DRIVER %q", cfg.StoreDriver)
	}
	if cfg.Environment == "production" {
		if cfg.DatabaseURL == "" {
			return Config{}, fmt.Errorf("DATABASE_URL is required in production")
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
