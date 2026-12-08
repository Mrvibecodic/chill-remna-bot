package model

import "errors"

var ErrAdminWelcomeChanged = errors.New("welcome text changed")

type AdminWebWelcome struct {
	Text          string               `json:"text"`
	ImageURL      string               `json:"image_url"`
	TelegramImage bool                 `json:"telegram_image"`
	HasFormatting bool                 `json:"has_formatting"`
	TextRevision  string               `json:"text_revision"`
	Entities      []AdminWelcomeEntity `json:"entities"`
}

// AdminWelcomeEntity describes a Telegram range. Original resolves private
// Telegram entity metadata against the current welcome message on the server.
type AdminWelcomeEntity struct {
	Type     string `json:"type"`
	Offset   int    `json:"offset"`
	Length   int    `json:"length"`
	URL      string `json:"url,omitempty"`
	Original *int   `json:"original,omitempty"`
}
