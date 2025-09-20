package main

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// Defaults
	defaultStalenessMin  = 10
	defaultCheckInterval = 600  // seconds
	defaultCooldownSec   = 30000 // seconds
)

var chains = []string{"base", "optimism", "moonbeam", "moonriver"}

// Token table per chain (schema assets_data_frequent."TOKEN")
var chainTokenTable = map[string]string{
	"base":     `assets_data."EURC"`,  // Updated based on analysis results
	"optimism": `assets_data_frequent."DAI"`,
	"moonbeam": `assets_data_frequent."FRAX"`,
	"moonriver": `assets_data_frequent."MOVR"`,
}

// Chain-specific staleness thresholds (3x average observed block time difference)
var chainStalenessThreshold = map[string]time.Duration{
	"base":     20 * time.Minute,   
	"optimism": 30 * time.Minute,   
	"moonbeam": 80 * time.Minute, 
	"moonriver": 90 * time.Minute, 
}

// Chain ID to name mapping for detailed alerts
var chainIdToName = map[int64]string{
	8453: "Base",
	10:   "Optimism", 
	1284: "Moonbeam",
	1285: "Moonriver",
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

// loadEnvFile loads environment variables from a file
func loadEnvFile(filename string) {
	file, err := os.Open(filename)
	if err != nil {
		return 
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue // Skip empty lines and comments
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}

		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])
		
		// Remove quotes if present
		if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = value[1 : len(value)-1]
		}

		os.Setenv(key, value)
	}
}

func loadConfig() Config {
	// Load .env file if it exists
	loadEnvFile(".env")
	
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
