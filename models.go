package main

import "time"

type BlockRow struct {
	ChainID           int64
	Number            int64
	BlockTimeUTC      time.Time
	ChainName         string        // For detailed alerts
	ThresholdExceeded time.Duration // For detailed alerts
}

type AssetRow struct {
	Chain             string
	TokenTable        string
	TokenAddr         string
	BlockNumber       int64
	BlockTimeUTC      time.Time
	ThresholdExceeded time.Duration // For detailed alerts
}

// Slack payload structures
type slackField struct {
	Title string `json:"title"`
	Value string `json:"value"`
	Short bool   `json:"short"`
}

type slackAttachment struct {
	Color  string       `json:"color,omitempty"`
	Title  string       `json:"title,omitempty"`
	Text   string       `json:"text,omitempty"`
	Fields []slackField `json:"fields,omitempty"`
}

type slackMsg struct {
	Text        string            `json:"text"`
	Username    string            `json:"username,omitempty"`
	IconEmoji   string            `json:"icon_emoji,omitempty"`
	Attachments []slackAttachment `json:"attachments,omitempty"`
}
