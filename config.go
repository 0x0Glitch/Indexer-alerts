package main

import (
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// Defaults
	defaultStalenessMin  = 10
	defaultCheckInterval = 60  // seconds
	defaultCooldownSec   = 300 // seconds
)

var chains = []string{"base", "optimism", "moonbeam", "moonriver"}

// Token table per chain (schema assets_data_frequent."TOKEN")
var chainTokenTable = map[string]string{
	"base":     `assets_data_frequent."EURC"`,
	"optimism": `assets_data_frequent."DAI"`,
	"moonbeam": `assets_data_frequent."FRAX"`,
	"moonriver": `assets_data_frequent."MOVR"`,
}

type Config struct {
	SlackWebhookURL string
	TgBotToken      string
	TgChatID        string

	StalenessThreshold time.Duration // minutes
	CheckInterval      time.Duration // seconds
	AlertCooldown      time.Duration // seconds

	BlockDBURLs map[string]string // chain -> DSN
	AssetDBURLs map[string]string // chain -> DSN
}

func loadConfig() Config {
	get := func(k string) string { return strings.TrimSpace(os.Getenv(k)) }

	parseInt := func(k string, def int) int {
		if v := get(k); v != "" {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n
			}
		}
		return def
	}

	cfg := Config{
		SlackWebhookURL:    get("SLACK_WEBHOOK_URL"),
		TgBotToken:         get("TELEGRAM_BOT_TOKEN"),
		TgChatID:           get("TELEGRAM_CHAT_ID"),
		StalenessThreshold: time.Duration(parseInt("STALENESS_THRESHOLD_MINUTES", defaultStalenessMin)) * time.Minute,
		CheckInterval:      time.Duration(parseInt("CHECK_INTERVAL_SECONDS", defaultCheckInterval)) * time.Second,
		AlertCooldown:      time.Duration(parseInt("ALERT_COOLDOWN_SECONDS", defaultCooldownSec)) * time.Second,
		BlockDBURLs:        map[string]string{},
		AssetDBURLs:        map[string]string{},
	}

	// Load DB URLs per chain; missing ones will be skipped
	for _, ch := range chains {
		uc := strings.ToUpper(ch) // BASE, OPTIMISM, etc.
		if dsn := get("BLOCK_DB_URL_" + uc); dsn != "" {
			cfg.BlockDBURLs[ch] = dsn
		}
		if dsn := get("ASSET_DB_URL_" + uc); dsn != "" {
			cfg.AssetDBURLs[ch] = dsn
		}
	}
	return cfg
}
