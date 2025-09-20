//go:build ignore
// +build ignore

package main

import (
	"bufio"
	"database/sql"
	"fmt"
	"os"
	"strings"

	_ "github.com/lib/pq"
)

// title capitalizes the first letter of each word (replacement for deprecated title)
func title(s string) string {
	words := strings.Fields(s)
	for i, word := range words {
		if len(word) > 0 {
			words[i] = strings.ToUpper(string(word[0])) + strings.ToLower(word[1:])
		}
	}
	return strings.Join(words, " ")
}

// Simple threshold analyzer - run with: go run analyze.go
func main() {
	fmt.Println("🔍 Analyzing Moonwell Chain Staleness Thresholds (Average-Based)")
	fmt.Println("================================================================")

	// Automatically load .env file
	loadEnvFile(".env")
	fmt.Println("📁 Environment variables loaded from .env file")
	fmt.Println()

	// Load config from environment variables
	dbConfigs := map[string]map[string]string{
		"blocks": {
			"base":      os.Getenv("BLOCK_DB_URL_BASE"),
			"optimism":  os.Getenv("BLOCK_DB_URL_OPTIMISM"),
			"moonbeam":  os.Getenv("BLOCK_DB_URL_MOONBEAM"),
			"moonriver": os.Getenv("BLOCK_DB_URL_MOONRIVER"),
		},
		"assets": {
			"base":      os.Getenv("ASSET_DB_URL_BASE"),
			"optimism":  os.Getenv("ASSET_DB_URL_OPTIMISM"),
			"moonbeam":  os.Getenv("ASSET_DB_URL_MOONBEAM"),
			"moonriver": os.Getenv("ASSET_DB_URL_MOONRIVER"),
		},
	}

	chainIDs := map[string]int64{
		"base":      8453,
		"optimism":  10,
		"moonbeam":  1284,
		"moonriver": 1285,
	}

	assetTables := map[string]string{
		"base":      "assets_data",
		"optimism":  `assets_data_frequent."DAI"`,
		"moonbeam":  `assets_data_frequent."FRAX"`,
		"moonriver": `assets_data_frequent."MOVR"`,
	}

	fmt.Println("🔗 BLOCK DATABASE ANALYSIS")
	fmt.Println("----------------------------------------")

	// Analyze block databases
	for chain, dsn := range dbConfigs["blocks"] {
		if dsn == "" {
			fmt.Printf("❌ %s: No database URL configured\n", title(chain))
			continue
		}

		avgGap := analyzeBlockDatabase(dsn, chain, chainIDs[chain])
		if avgGap > 0 {
			recommendedThreshold := int64(float64(avgGap) * 3.0 / 60.0) // 3x average converted to minutes
			fmt.Printf("✅ %s: Avg gap = %.1f seconds (%.1f min) → Recommended threshold: %d minutes\n",
				title(chain), avgGap, avgGap/60.0, recommendedThreshold)
		}
	}

	fmt.Println("\n💰 ASSET DATABASE ANALYSIS")
	fmt.Println("----------------------------------------")

	// Analyze asset databases
	for chain, dsn := range dbConfigs["assets"] {
		if dsn == "" {
			fmt.Printf("❌ %s: No database URL configured\n", title(chain))
			continue
		}

		avgGap := analyzeAssetDatabase(dsn, chain, assetTables[chain])
		if avgGap > 0 {
			recommendedThreshold := int64(float64(avgGap) * 3.0 / 60.0) // 3x average converted to minutes
			fmt.Printf("✅ %s (%s): Avg gap = %.1f seconds (%.1f min) → Recommended threshold: %d minutes\n",
				title(chain), assetTables[chain], avgGap, avgGap/60.0, recommendedThreshold)
		}
	}

	fmt.Println("\n🎯 RECOMMENDED CONFIGURATION")
	fmt.Println("==================================================")
	fmt.Println("Update your config.go with these values:")
	fmt.Println("(Replace the current chainStalenessThreshold map)")
}

func analyzeBlockDatabase(dsn, chain string, chainID int64) float64 {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		fmt.Printf("❌ %s blocks: Connection error - %v\n", title(chain), err)
		return 0
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		fmt.Printf("❌ %s blocks: Ping error - %v\n", title(chain), err)
		return 0
	}

	query := `
	WITH time_diffs AS (
		SELECT 
			timestamp - LAG(timestamp) OVER (ORDER BY number) AS time_diff
		FROM ponder_sync.blocks
		WHERE chain_id = $1
		ORDER BY number DESC
		LIMIT 1000
	)
	SELECT COALESCE(AVG(time_diff), 0) as avg_gap
	FROM time_diffs
	WHERE time_diff > 0;
	`

	var avgGap float64
	err = db.QueryRow(query, chainID).Scan(&avgGap)
	if err != nil {
		fmt.Printf("❌ %s blocks: Query error - %v\n", title(chain), err)
		return 0
	}

	return avgGap
}

func analyzeAssetDatabase(dsn, chain, tableName string) float64 {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		fmt.Printf("❌ %s assets: Connection error - %v\n", title(chain), err)
		return 0
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		fmt.Printf("❌ %s assets: Ping error - %v\n", title(chain), err)
		return 0
	}

	query := fmt.Sprintf(`
	WITH time_diffs AS (
		SELECT 
			block_timestamp::bigint - LAG(block_timestamp::bigint) OVER (ORDER BY block_number) AS time_diff
		FROM %s
		ORDER BY block_number DESC  
		LIMIT 1000
	)
	SELECT COALESCE(AVG(time_diff), 0) as avg_gap
	FROM time_diffs
	WHERE time_diff > 0;
	`, tableName)

	var avgGap float64
	err = db.QueryRow(query).Scan(&avgGap)
	if err != nil {
		fmt.Printf("❌ %s assets (%s): Query error - %v\n", title(chain), tableName, err)
		return 0
	}

	return avgGap
}

// loadEnvFile loads environment variables from a .env file
func loadEnvFile(filename string) {
	file, err := os.Open(filename)
	if err != nil {
		fmt.Printf("⚠️  Warning: Could not open %s file: %v\n", filename, err)
		return
	}
	defer file.Close()

	fmt.Printf("📄 Loading environment variables from %s...\n", filename)

	scanner := bufio.NewScanner(file)
	count := 0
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
		count++
	}

	fmt.Printf("✅ Loaded %d environment variables\n", count)
}
