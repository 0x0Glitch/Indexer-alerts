package main

import (
	"database/sql"
	"fmt"
	"time"
)

func latestBlock(db *sql.DB) (*BlockRow, error) {
	const q = `
SELECT chain_id, number, timestamp
FROM ponder_sync.blocks 
ORDER BY number DESC 
LIMIT 1;
`
	var (
		chainID int64
		number  int64
		ts      int64
	)
	if err := db.QueryRow(q).Scan(&chainID, &number, &ts); err != nil {
		return nil, err
	}
	return &BlockRow{
		ChainID:      chainID,
		Number:       number,
		BlockTimeUTC: time.Unix(ts, 0).UTC(),
	}, nil
}

// latestAsset fetches the most recent asset data from the specified token table
func latestAsset(db *sql.DB, chain, tokenTable string) (*AssetRow, error) {
	// Validate tokenTable to prevent SQL injection - must be from our whitelist
	validTables := map[string]bool{
		`assets_data."EURC"`: true,
		`assets_data_frequent."DAI"`: true,
		`assets_data_frequent."FRAX"`: true,
		`assets_data_frequent."MOVR"`: true,
		`assets_data`: true, // For backward compatibility
	}
	
	if !validTables[tokenTable] {
		return nil, fmt.Errorf("invalid token table: %s", tokenTable)
	}
	
	// Cast block_timestamp (numeric) -> bigint so we can read as Unix seconds.
	q := fmt.Sprintf(`
SELECT m_token_address, block_number, COALESCE(block_timestamp::bigint, 0)
FROM %s
ORDER BY block_number DESC
LIMIT 1;
`, tokenTable)

	var (
		addr string
		num  int64
		ts   int64
	)
	if err := db.QueryRow(q).Scan(&addr, &num, &ts); err != nil {
		return nil, err
	}
	return &AssetRow{
		Chain:        chain,
		TokenTable:   tokenTable,
		TokenAddr:    addr,
		BlockNumber:  num,
		BlockTimeUTC: time.Unix(ts, 0).UTC(),
	}, nil
}
