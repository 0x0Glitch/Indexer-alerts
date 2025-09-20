package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// postSlack sends a message to Slack webhook
func (m *Monitor) postSlack(msg slackMsg) error {
	if strings.TrimSpace(m.cfg.SlackWebhookURL) == "" {
		return nil // Slack disabled
	}
	body, _ := json.Marshal(msg)
	resp, err := http.Post(m.cfg.SlackWebhookURL, "application/json", bytes.NewReader(body))

	if err != nil {
		return fmt.Errorf("slack: %w", err)
	}

	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("slack bad status: %s", resp.Status)
	}
	return nil
}

// postTelegram sends a message to Telegram bot API
func (m *Monitor) postTelegram(text string) error {
	if m.cfg.TgBotToken == "" || m.cfg.TgChatID == "" {
		return nil 
	}
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", m.cfg.TgBotToken)

	payload := map[string]any{
		"chat_id":                  m.cfg.TgChatID,
		"text":                     text,
		"parse_mode":               "HTML", 
		"disable_web_page_preview": true,
	}

	body, _ := json.Marshal(payload)
	resp, err := http.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("telegram: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram bad status: %s", resp.Status)
	}
	return nil
}

// sendStartupMessage sends initial notification when monitor starts
func (m *Monitor) sendStartupMessage() error {

	var monitorInfo strings.Builder
	monitorInfo.WriteString("🚀 Moonwell Monitor Started\n\n")
	monitorInfo.WriteString("⚙️ Configuration:\n")
	monitorInfo.WriteString(fmt.Sprintf("• Check interval: %s\n", m.cfg.CheckInterval))
	monitorInfo.WriteString(fmt.Sprintf("• Staleness threshold: %s\n", m.cfg.StalenessThreshold))
	monitorInfo.WriteString(fmt.Sprintf("• Alert cooldown: %s\n\n", m.cfg.AlertCooldown))
	monitorInfo.WriteString(fmt.Sprintf("• Block databases: %d chains\n", len(m.blocksDB)))
	monitorInfo.WriteString(fmt.Sprintf("• Asset databases: %d chains\n", len(m.assetsDB)))
	
	if len(m.blocksDB) > 0 {
		monitorInfo.WriteString("\n🔗 Block monitoring:")
		for chain := range m.blocksDB {
			monitorInfo.WriteString(fmt.Sprintf("\n  • %s", title(chain)))
		}
	}
	
	if len(m.assetsDB) > 0 {
		monitorInfo.WriteString("\n\n💰 Asset monitoring:")
		for chain := range m.assetsDB {
			if tokenTable, ok := chainTokenTable[chain]; ok {
				monitorInfo.WriteString(fmt.Sprintf("\n  • %s → %s", title(chain), tokenTable))
			}
		}
	}
	
	monitorInfo.WriteString("\n\n✅ Ready to monitor for staleness alerts!")


	if err := m.postSlack(slackMsg{
		Text:      "🚀 Moonwell Monitor Started",
		Username:  "Indexer Monitor",
		IconEmoji: ":rocket:",
		Attachments: []slackAttachment{{
			Color: "good",
			Title: "Monitor Status",
			Text:  monitorInfo.String(),
		}},
	}); err != nil {
		return fmt.Errorf("slack startup: %w", err)
	}

	// Send to Telegram if configured
	if err := m.postTelegram(fmt.Sprintf("<b>%s</b>", monitorInfo.String())); err != nil {
		return fmt.Errorf("telegram startup: %w", err)
	}

	return nil
}

// sendStale sends staleness alert notifications  
func (m *Monitor) sendStale(staleBlocks []BlockRow, staleAssets []AssetRow) error {
	var atts []slackAttachment

	if len(staleBlocks) > 0 {
		fields := make([]slackField, 0, len(staleBlocks))
		for _, b := range staleBlocks {
			age := time.Since(b.BlockTimeUTC)
			
			// Get proper chain name from chain_id
			chainName, ok := chainIdToName[b.ChainID]
			if !ok {
				chainName = fmt.Sprintf("Chain ID %d", b.ChainID)
			}
			
			fields = append(fields, slackField{
				Title: fmt.Sprintf("🚨 %s Block Stream STALE", chainName),
				Value: fmt.Sprintf("**STALENESS DETECTED**\nChain: %s (%s)\nLatest Block: #%d\nAge: %s (exceeds %s threshold)\nLast Block Time: %s UTC\nStatus: CRITICAL - No new blocks produced",
					chainName, b.ChainName, b.Number, fmtDuration(age), fmtDuration(b.ThresholdExceeded), b.BlockTimeUTC.Format("2006-01-02 15:04:05")),
				Short: false,
			})
		}
		atts = append(atts, slackAttachment{
			Color:  "danger", 
			Title:  "🚨 CRITICAL: Block Production Stopped",
			Text:   "One or more chains have stopped producing blocks beyond their maximum expected interval.",
			Fields: fields,
		})
	}

	if len(staleAssets) > 0 {
		fields := make([]slackField, 0, len(staleAssets))
		for _, a := range staleAssets {
			age := time.Since(a.BlockTimeUTC)
			
			// Get proper chain name  
			chainName := title(a.Chain)
			
			fields = append(fields, slackField{
				Title: fmt.Sprintf("💰 %s Asset Data STALE", chainName),
				Value: fmt.Sprintf("**INDEXER STALENESS DETECTED**\nChain: %s\nAsset Table: %s\nToken Address: %s\nLatest Block: #%d\nAge: %s (exceeds %s threshold)\nLast Update: %s UTC\nStatus: CRITICAL - Asset indexing stopped",
					chainName, a.TokenTable, shortAddr(a.TokenAddr), a.BlockNumber, fmtDuration(age), fmtDuration(a.ThresholdExceeded), a.BlockTimeUTC.Format("2006-01-02 15:04:05")),
				Short: false,
			})
		}
		atts = append(atts, slackAttachment{
			Color:  "danger",
			Title:  "💰 CRITICAL: Asset Indexing Stopped", 
			Text:   "One or more asset indexers have stopped updating beyond their maximum expected interval.",
			Fields: fields,
		})
	}

	alertTitle := ":rotating_light: INDEXER STALENESS ALERT"
	if err := m.postSlack(slackMsg{
		Text:        alertTitle,
		Username:    "Indexer Monitor",
		IconEmoji:   ":rotating_light:",
		Attachments: atts,
	}); err != nil {
		return err
	}

	// Detailed Telegram notification (HTML)
	var tb strings.Builder
	tb.WriteString("<b>🚨 CRITICAL STALENESS ALERT 🚨</b>\n\n")
	
	if len(staleBlocks) > 0 {
		tb.WriteString("<b>⛓️ BLOCK PRODUCTION STOPPED</b>\n")
		for _, b := range staleBlocks {
			chainName, ok := chainIdToName[b.ChainID]
			if !ok {
				chainName = fmt.Sprintf("Chain %d", b.ChainID)
			}
			age := time.Since(b.BlockTimeUTC)
			tb.WriteString(fmt.Sprintf("📍 <b>%s</b> (%s)\n", chainName, b.ChainName))
			tb.WriteString(fmt.Sprintf("   Latest Block: #%d\n", b.Number))
			tb.WriteString(fmt.Sprintf("   Age: <code>%s</code> (exceeds %s threshold)\n", fmtDuration(age), fmtDuration(b.ThresholdExceeded)))
			tb.WriteString(fmt.Sprintf("   Last Block: %s UTC\n", b.BlockTimeUTC.Format("15:04:05 Jan 2")))
			tb.WriteString("   Status: <b>CRITICAL</b> - No new blocks\n\n")
		}
	}
	
	if len(staleAssets) > 0 {
		tb.WriteString("<b>⛓️ ASSET INDEXING STOPPED</b>\n")
		for _, a := range staleAssets {
			chainName := title(a.Chain)
			age := time.Since(a.BlockTimeUTC)
			tb.WriteString(fmt.Sprintf("📍 <b>%s Asset Data</b>\n", chainName))
			tb.WriteString(fmt.Sprintf("   Table: <code>%s</code>\n", a.TokenTable))
			tb.WriteString(fmt.Sprintf("   Latest Block: #%d\n", a.BlockNumber))
			tb.WriteString(fmt.Sprintf("   Age: <code>%s</code> (exceeds %s threshold)\n", fmtDuration(age), fmtDuration(a.ThresholdExceeded)))
			tb.WriteString(fmt.Sprintf("   Last Update: %s UTC\n", a.BlockTimeUTC.Format("15:04:05 Jan 2")))
			tb.WriteString("   Status: <b>CRITICAL</b> - Indexer stopped\n\n")
		}
	}
	
	tb.WriteString("⚠️ <b>ACTION REQUIRED:</b> Check indexer processes immediately!")
	return m.postTelegram(tb.String())
}

// sendRecovery sends recovery notification when staleness is resolved
func (m *Monitor) sendRecovery(recBlocks []BlockRow, recAssets []AssetRow) error {
	if len(recBlocks) == 0 && len(recAssets) == 0 {
		return nil
	}
	var atts []slackAttachment
	if len(recBlocks) > 0 {
		fields := make([]slackField, 0, len(recBlocks))
		for _, b := range recBlocks {
			age := time.Since(b.BlockTimeUTC)
			
			chainName, ok := chainIdToName[b.ChainID]
			if !ok {
				chainName = fmt.Sprintf("Chain ID %d", b.ChainID)
			}
			
			fields = append(fields, slackField{
				Title: fmt.Sprintf("✅ %s Block Stream RECOVERED", chainName),
				Value: fmt.Sprintf("**RECOVERY CONFIRMED**\nChain: %s (%s)\nLatest Block: #%d\nCurrent Age: %s (within %s threshold)\nRecovery Time: %s UTC\nStatus: HEALTHY - Block production resumed",
					chainName, b.ChainName, b.Number, fmtDuration(age), fmtDuration(b.ThresholdExceeded), b.BlockTimeUTC.Format("2006-01-02 15:04:05")),
				Short: false,
			})
		}
		atts = append(atts, slackAttachment{
			Color:  "good",
			Title:  "✅ Block Production Resumed",
			Text:   "Block streams have recovered and are producing blocks normally.",
			Fields: fields,
		})
	}
	if len(recAssets) > 0 {
		fields := make([]slackField, 0, len(recAssets))
		for _, a := range recAssets {
			age := time.Since(a.BlockTimeUTC)
			chainName := title(a.Chain)
			
			fields = append(fields, slackField{
				Title: fmt.Sprintf("✅ %s Asset Indexing RECOVERED", chainName),
				Value: fmt.Sprintf("**INDEXER RECOVERY CONFIRMED**\nChain: %s\nAsset Table: %s\nLatest Block: #%d\nCurrent Age: %s (within %s threshold)\nRecovery Time: %s UTC\nStatus: HEALTHY - Indexing resumed",
					chainName, a.TokenTable, a.BlockNumber, fmtDuration(age), fmtDuration(a.ThresholdExceeded), a.BlockTimeUTC.Format("2006-01-02 15:04:05")),
				Short: false,
			})
		}
		atts = append(atts, slackAttachment{
			Color:  "good",
			Title:  "✅ Asset Indexing Resumed",
			Text:   "Asset indexers have recovered and are processing data normally.",
			Fields: fields,
		})
	}

	if err := m.postSlack(slackMsg{
		Text:        ":white_check_mark: INDEXER RECOVERY",
		Username:    "Indexer Monitor",
		IconEmoji:   ":white_check_mark:",
		Attachments: atts,
	}); err != nil {
		return err
	}

	var tb strings.Builder
	tb.WriteString("<b>✅ RECOVERY COMPLETE ✅</b>\n\n")
	
	if len(recBlocks) > 0 {
		tb.WriteString("<b>⛓️ BLOCK PRODUCTION RESUMED</b>\n")
		for _, b := range recBlocks {
			chainName, ok := chainIdToName[b.ChainID]
			if !ok {
				chainName = fmt.Sprintf("Chain %d", b.ChainID)
			}
			age := time.Since(b.BlockTimeUTC)
			tb.WriteString(fmt.Sprintf("📍 <b>%s</b> (%s)\n", chainName, b.ChainName))
			tb.WriteString(fmt.Sprintf("   Latest Block: #%d\n", b.Number))
			tb.WriteString(fmt.Sprintf("   Age: <code>%s</code> (within %s threshold)\n", fmtDuration(age), fmtDuration(b.ThresholdExceeded)))
			tb.WriteString(fmt.Sprintf("   Recovery: %s UTC\n", b.BlockTimeUTC.Format("15:04:05 Jan 2")))
			tb.WriteString("   Status: <b>HEALTHY</b> ✅\n\n")
		}
	}
	
	if len(recAssets) > 0 {
		tb.WriteString("<b>⛓️ ASSET INDEXING RESUMED</b>\n")
		for _, a := range recAssets {
			chainName := title(a.Chain)
			age := time.Since(a.BlockTimeUTC)
			tb.WriteString(fmt.Sprintf("📍 <b>%s Asset Data</b>\n", chainName))
			tb.WriteString(fmt.Sprintf("   Table: <code>%s</code>\n", a.TokenTable))
			tb.WriteString(fmt.Sprintf("   Latest Block: #%d\n", a.BlockNumber))
			tb.WriteString(fmt.Sprintf("   Age: <code>%s</code> (within %s threshold)\n", fmtDuration(age), fmtDuration(a.ThresholdExceeded)))
			tb.WriteString(fmt.Sprintf("   Recovery: %s UTC\n", a.BlockTimeUTC.Format("15:04:05 Jan 2")))
			tb.WriteString("   Status: <b>HEALTHY</b> ✅\n\n")
		}
	}
	
	tb.WriteString("🎉 <b>All systems operational!</b> Monitoring continues...")
	return m.postTelegram(tb.String())
}
