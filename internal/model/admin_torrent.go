package model

import "errors"

// ErrTorrentUnblockPartial means the panel accepted the unblock, but bot-side
// report closure or notification could not be completed.
var ErrTorrentUnblockPartial = errors.New("IP unblocked; bot follow-up incomplete")

type AdminWebTorrent struct {
	NotifyAdmin       bool   `json:"notify_admin"`
	NotifyUser        bool   `json:"notify_user"`
	StrikeLimit       int    `json:"strike_limit"`
	WebhookConfigured bool   `json:"webhook_configured"`
	UnblockText       string `json:"unblock_text"`
	HasFormatting     bool   `json:"has_formatting"`
}

type AdminWebTorrentReport struct {
	UserID       string `json:"user_id"`
	Username     string `json:"username"`
	IP           string `json:"ip"`
	Node         string `json:"node"`
	BlockSeconds int    `json:"block_seconds"`
	CreatedAt    string `json:"created_at"`
	Last30Days   int    `json:"last_30_days,omitempty"`
}
