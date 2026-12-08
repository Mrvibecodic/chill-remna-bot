package model

type AdminWebhookGuide struct {
	Container string `json:"container"`
	Port      string `json:"port"`
	Host      string `json:"host"`
	Paths     string `json:"paths"`
	Caddy     string `json:"caddy"`
	Nginx     string `json:"nginx"`
}

type AdminWebWebhook struct {
	ListenAddr       string `json:"listen_addr"`
	PublicBaseURL    string `json:"public_base_url"`
	EffectiveBaseURL string `json:"effective_base_url"`
	Domain           string `json:"domain"`
	TLS              bool   `json:"tls"`
	SecretSet        bool   `json:"secret_set"`
	SecretHint       string `json:"secret_hint"`
}
