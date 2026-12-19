package model

type AdminWebMail struct {
	Enabled     bool   `json:"enabled"`
	Mode        string `json:"mode"`
	From        string `json:"from"`
	FromName    string `json:"from_name"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	User        string `json:"user"`
	TLS         string `json:"tls"`
	APIURL      string `json:"api_url"`
	PasswordSet bool   `json:"password_set"`
	APIKeySet   bool   `json:"api_key_set"`
	APIKeyHint  string `json:"api_key_hint"`
	Ready       bool   `json:"ready"`
}
