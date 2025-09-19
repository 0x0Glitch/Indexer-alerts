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
		return nil // Telegram disabled
	}
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", m.cfg.TgBotToken)
	payload := map[string]any{
		"chat_id":                  m.cfg.TgChatID,
		"text":                     text,
		"parse_mode":               "HTML", // simple & safe formatting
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
	// Get enabled monitoring info
	var monitorInfo strings.Builder
	monitorInfo.WriteString("🚀 Moonwell Monitor Started\n\n")
	monitorInfo.WriteString(fmt.Sprintf("⚙️ Configuration:\n"))
	monitorInfo.WriteString(fmt.Sprintf("• Check interval: %s\n", m.cfg.CheckInterval))
	monitorInfo.WriteString(fmt.Sprintf("• Staleness threshold: %s\n", m.cfg.StalenessThreshold))
	monitorInfo.WriteString(fmt.Sprintf("• Alert cooldown: %s\n\n", m.cfg.AlertCooldown))
	monitorInfo.WriteString(fmt.Sprintf("• Block databases: %d chains\n", len(m.blocksDB)))
	monitorInfo.WriteString(fmt.Sprintf("• Asset databases: %d chains\n", len(m.assetsDB)))
	
	if len(m.blocksDB) > 0 {
		monitorInfo.WriteString("\n🔗 Block monitoring:")
		for chain := range m.blocksDB {
			monitorInfo.WriteString(fmt.Sprintf("\n  • %s", strings.Title(chain)))
		}
	}
	
	if len(m.assetsDB) > 0 {
		monitorInfo.WriteString("\n\n💰 Asset monitoring:")
		for chain := range m.assetsDB {
			if tokenTable, ok := chainTokenTable[chain]; ok {
				monitorInfo.WriteString(fmt.Sprintf("\n  • %s → %s", strings.Title(chain), tokenTable))
			}
		}
	}
	
	monitorInfo.WriteString("\n\n✅ Ready to monitor for staleness alerts!")

	// Send to Slack if configured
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
			fields = append(fields, slackField{
				Title: fmt.Sprintf("Blocks • chain_id=%d", b.ChainID),
				Value: fmt.Sprintf("Latest #%d\nLast seen: %s ago\nTime: %s UTC",
					b.Number, fmtDuration(age), b.BlockTimeUTC.Format("2006-01-02 15:04:05")),
				Short: true,
			})
		}
		atts = append(atts, slackAttachment{
			Color:  "danger",
			Title:  "Block stream stale",
			Text:   fmt.Sprintf("Exceeded threshold (%s).", m.cfg.StalenessThreshold),
			Fields: fields,
		})
	}

	if len(staleAssets) > 0 {
		fields := make([]slackField, 0, len(staleAssets))
		for _, a := range staleAssets {
			age := time.Since(a.BlockTimeUTC)
			fields = append(fields, slackField{
				Title: fmt.Sprintf("Assets • %s", a.Chain),
				Value: fmt.Sprintf("%s (addr %s)\nBlock #%d\nLast update: %s ago\nTime: %s UTC",
					a.TokenTable, shortAddr(a.TokenAddr), a.BlockNumber, fmtDuration(age),
					a.BlockTimeUTC.Format("2006-01-02 15:04:05")),
				Short: true,
			})
		}
		atts = append(atts, slackAttachment{
			Color:  "danger",
			Title:  "Asset tables stale",
			Text:   fmt.Sprintf("Exceeded threshold (%s).", m.cfg.StalenessThreshold),
			Fields: fields,
		})
	}

	title := ":rotating_light: INDEXER STALENESS ALERT"
	if err := m.postSlack(slackMsg{
		Text:        title,
		Username:    "Indexer Monitor",
		IconEmoji:   ":rotating_light:",
		Attachments: atts,
	}); err != nil {
		return err
	}

	// Telegram summary (HTML)
	var tb strings.Builder
	tb.WriteString("<b>\u26A0\uFE0F INDEXER STALENESS</b>\n")
	if len(staleBlocks) > 0 {
		tb.WriteString("\n<b>Blocks</b>\n")
		for _, b := range staleBlocks {
			tb.WriteString(fmt.Sprintf("chain_id=%d • #%d • %s ago\n",
				b.ChainID, b.Number, fmtDuration(time.Since(b.BlockTimeUTC))))
		}
	}
	if len(staleAssets) > 0 {
		tb.WriteString("\n<b>Assets</b>\n")
		for _, a := range staleAssets {
			tb.WriteString(fmt.Sprintf("%s @ %s • #%d • %s ago\n",
				a.TokenTable, a.Chain, a.BlockNumber, fmtDuration(time.Since(a.BlockTimeUTC))))
		}
	}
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
			fields = append(fields, slackField{
				Title: fmt.Sprintf("Blocks • chain_id=%d", b.ChainID),
				Value: fmt.Sprintf("Latest #%d • age %s • %s UTC",
					b.Number, fmtDuration(age), b.BlockTimeUTC.Format("2006-01-02 15:04:05")),
				Short: true,
			})
		}
		atts = append(atts, slackAttachment{
			Color:  "good",
			Title:  "Block stream recovered",
			Fields: fields,
		})
	}
	if len(recAssets) > 0 {
		fields := make([]slackField, 0, len(recAssets))
		for _, a := range recAssets {
			age := time.Since(a.BlockTimeUTC)
			fields = append(fields, slackField{
				Title: fmt.Sprintf("Assets • %s", a.Chain),
				Value: fmt.Sprintf("%s • #%d • age %s • %s UTC",
					a.TokenTable, a.BlockNumber, fmtDuration(age),
					a.BlockTimeUTC.Format("2006-01-02 15:04:05")),
				Short: true,
			})
		}
		atts = append(atts, slackAttachment{
			Color:  "good",
			Title:  "Asset tables recovered",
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
	tb.WriteString("<b>\u2705 INDEXER RECOVERY</b>\n")
	if len(recBlocks) > 0 {
		tb.WriteString("\n<b>Blocks</b>\n")
		for _, b := range recBlocks {
			tb.WriteString(fmt.Sprintf("chain_id=%d • #%d • age %s\n",
				b.ChainID, b.Number, fmtDuration(time.Since(b.BlockTimeUTC))))
		}
	}
	if len(recAssets) > 0 {
		tb.WriteString("\n<b>Assets</b>\n")
		for _, a := range recAssets {
			tb.WriteString(fmt.Sprintf("%s @ %s • #%d • age %s\n",
				a.TokenTable, a.Chain, a.BlockNumber, fmtDuration(time.Since(a.BlockTimeUTC))))
		}
	}
	return m.postTelegram(tb.String())
}
