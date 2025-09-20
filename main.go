package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	_ "github.com/lib/pq"
)

type Monitor struct {
	cfg Config
	blocksDB map[string]*sql.DB // chain -> db
	assetsDB map[string]*sql.DB // chain -> db
	stateMu sync.RWMutex
	lastAlert   map[string]time.Time
	consecStale map[string]int
}


func main() {
	cfg := loadConfig()
	m, err := NewMonitor(cfg)
	if err != nil {
		log.Fatalf("init: %v", err)
	}
	defer m.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// graceful shutdown
	sigc := make(chan os.Signal, 1)
	signal.Notify(sigc, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigc
		log.Println("signal received, shutting down…")
		cancel()
	}()

	log.Printf("monitor start | interval=%s | threshold=%s | cooldown=%s",
		cfg.CheckInterval, cfg.StalenessThreshold, cfg.AlertCooldown)

	// Send startup notification
	if err := m.sendStartupMessage(); err != nil {
		log.Printf("startup message failed: %v", err)
	}

	if err := m.Run(ctx); err != nil && err != context.Canceled {
		log.Fatalf("monitor: %v", err)
	}
	log.Println("stopped gracefully")
}


func NewMonitor(cfg Config) (*Monitor, error) {
	m := &Monitor{
		cfg:         cfg,
		blocksDB:    map[string]*sql.DB{},
		assetsDB:    map[string]*sql.DB{},
		lastAlert:   map[string]time.Time{},
		consecStale: map[string]int{},
	}

	// open block DBs
	for chain, dsn := range cfg.BlockDBURLs {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			// Close all previously opened connections before returning
			for _, openDB := range m.blocksDB {
				openDB.Close()
			}
			return nil, fmt.Errorf("block db %s open: %w", chain, err)
		}
		if err := db.Ping(); err != nil {
			db.Close()
			// Close all previously opened connections before returning
			for _, openDB := range m.blocksDB {
				openDB.Close()
			}
			return nil, fmt.Errorf("block db %s ping: %w", chain, err)
		}
		db.SetMaxOpenConns(5)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(30 * time.Minute)
		m.blocksDB[chain] = db
	}

	// open asset DBs
	for chain, dsn := range cfg.AssetDBURLs {
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			// Close all previously opened connections before returning
			for _, openDB := range m.blocksDB {
				openDB.Close()
			}
			for _, openDB := range m.assetsDB {
				openDB.Close()
			}
			return nil, fmt.Errorf("asset db %s open: %w", chain, err)
		}
		if err := db.Ping(); err != nil {
			db.Close()
			// Close all previously opened connections before returning
			for _, openDB := range m.blocksDB {
				openDB.Close()
			}
			for _, openDB := range m.assetsDB {
				openDB.Close()
			}
			return nil, fmt.Errorf("asset db %s ping: %w", chain, err)
		}
		db.SetMaxOpenConns(5)
		db.SetMaxIdleConns(5)
		db.SetConnMaxLifetime(30 * time.Minute)
		m.assetsDB[chain] = db
	}
	return m, nil
}


func (m *Monitor) Close() {
	for _, db := range m.blocksDB {
		_ = db.Close()
	}
	for _, db := range m.assetsDB {
		_ = db.Close()
	}
}


func (m *Monitor) Run(ctx context.Context) error {
	// initial on start
	if err := m.oneSweep(); err != nil {
		log.Printf("initial sweep error: %v", err)
	}

	ticker := time.NewTicker(m.cfg.CheckInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if err := m.oneSweep(); err != nil {
				log.Printf("sweep error: %v", err)
			}
		}
	}
}


func (m *Monitor) oneSweep() error {
	// Gather stale & recovered for blocks and assets
	var (
		staleBlocks     []BlockRow
		recoveredBlocks []BlockRow
		staleAssets     []AssetRow
		recoveredAssets []AssetRow
	)

	// --- Blocks ---
	for chain, db := range m.blocksDB {
		row, err := latestBlock(db)
		if err != nil {
			log.Printf("blocks[%s]: %v", chain, err)
			continue
		}
		key := "block:" + chain
		
		// Use chain-specific staleness threshold
		threshold, ok := chainStalenessThreshold[chain]
		if !ok {
			threshold = m.cfg.StalenessThreshold // fallback to global
		}
		nowStale := time.Since(row.BlockTimeUTC) > threshold

		m.stateMu.Lock()
		wasStale := m.consecStale[key] > 0
		if nowStale {
			m.consecStale[key]++
			if m.shouldFireLocked(key) {
				// Add chain info for detailed alerts
				row.ChainName = chain
				row.ThresholdExceeded = threshold
				staleBlocks = append(staleBlocks, *row)
				m.lastAlert[key] = time.Now()
			}
		} else {
			if wasStale {
				// Add chain info for recovery alerts
				row.ChainName = chain
				row.ThresholdExceeded = threshold
				recoveredBlocks = append(recoveredBlocks, *row)
			}
			m.consecStale[key] = 0
		}
		m.stateMu.Unlock()
	}

	// --- Assets ---
	for chain, db := range m.assetsDB {
		tokenTable, ok := chainTokenTable[chain]
		if !ok {
			continue
		}
		row, err := latestAsset(db, chain, tokenTable)
		if err != nil {
			log.Printf("assets[%s]: %v", chain, err)
			continue
		}
		key := "asset:" + chain
		
		// Use chain-specific staleness threshold
		threshold, ok := chainStalenessThreshold[chain]
		if !ok {
			threshold = m.cfg.StalenessThreshold // fallback to global
		}
		nowStale := time.Since(row.BlockTimeUTC) > threshold

		m.stateMu.Lock()
		wasStale := m.consecStale[key] > 0
		if nowStale {
			m.consecStale[key]++
			if m.shouldFireLocked(key) {
				// Add threshold info for detailed alerts
				row.ThresholdExceeded = threshold
				staleAssets = append(staleAssets, *row)
				m.lastAlert[key] = time.Now()
			}
		} else {
			if wasStale {
				// Add chain name for recovery alerts
				row.ThresholdExceeded = threshold
				recoveredAssets = append(recoveredAssets, *row)
			}
			m.consecStale[key] = 0
		}
		m.stateMu.Unlock()
	}

	// Send alerts (aggregate per category)
	if len(staleBlocks) > 0 || len(staleAssets) > 0 {
		if err := m.sendStale(staleBlocks, staleAssets); err != nil {
			log.Printf("send stale: %v", err)
		}
	}
	if len(recoveredBlocks) > 0 || len(recoveredAssets) > 0 {
		if err := m.sendRecovery(recoveredBlocks, recoveredAssets); err != nil {
			log.Printf("send recovery: %v", err)
		}
	}

	if len(staleBlocks)+len(staleAssets)+len(recoveredBlocks)+len(recoveredAssets) == 0 {
		log.Printf("healthy | chains checked: blocks=%d assets=%d",
			len(m.blocksDB), len(m.assetsDB))
	}
	return nil
}

func (m *Monitor) shouldFireLocked(key string) bool {
	last, ok := m.lastAlert[key]
	if !ok {
		return true
	}
	return time.Since(last) >= m.cfg.AlertCooldown
}
