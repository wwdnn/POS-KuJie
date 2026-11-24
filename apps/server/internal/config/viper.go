package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

// envKeys maps config keys to the environment names the deployment already
// uses. Secrets (database.url) come from the environment, never config.json.
var envKeys = map[string]string{
	"app.env":                       "APP_ENV",
	"web.port":                      "PORT",
	"web.bind_host":                 "BIND_HOST",
	"web.public_base_url":           "PUBLIC_BASE_URL",
	"metrics.port":                  "METRICS_PORT",
	"media.dir":                     "MEDIA_DIR",
	"log.level":                     "LOG_LEVEL",
	"database.url":                  "DATABASE_URL",
	"integrations.sheets_url":       "SHEETS_WEBHOOK_URL",
	"integrations.telegram_url":     "TELEGRAM_BOT_URL",
	"integrations.telegram_chat_id": "TELEGRAM_CHAT_ID",
	"worker.concurrency":            "WORKER_CONCURRENCY",
}

func NewViper() *viper.Viper {
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("json")
	v.AddConfigPath("./")
	v.AddConfigPath("../")
	if err := v.ReadInConfig(); err != nil {
		panic(fmt.Errorf("fatal error config file: %w", err))
	}
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	for key, env := range envKeys {
		if err := v.BindEnv(key, env); err != nil {
			panic(err)
		}
	}
	return v
}
