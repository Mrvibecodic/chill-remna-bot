package model

import "errors"

var (
	ErrPanelVerification  = errors.New("verification failed")
	ErrPanelTokenRequired = errors.New("token required")
	ErrPanelChanged       = errors.New("panel settings changed")
)

type AdminWebPanel struct {
	URL                string `json:"url"`
	Local              bool   `json:"local"`
	InstallType        string `json:"install_type"`
	TokenSet           bool   `json:"token_set"`
	APIKeySet          bool   `json:"api_key_set"`
	CookieSet          bool   `json:"cookie_set"`
	TokenHint          string `json:"token_hint"`
	APIKeyHint         string `json:"api_key_hint"`
	CookieHint         string `json:"cookie_hint"`
	APIKeyFromEnv      bool   `json:"api_key_from_env"`
	SubscriptionDomain string `json:"subscription_domain"`
}
