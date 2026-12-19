package model

type AdminWebBackup struct {
	Hours         int    `json:"hours"`
	ChatID        string `json:"chat_id"`
	PasswordSet   bool   `json:"password_set"`
	BotSet        bool   `json:"bot_set"`
	BotHint       string `json:"bot_hint"`
	BotName       string `json:"bot_name"`
	LastAt        string `json:"last_at"`
	AutoPayHeld   bool   `json:"autopay_held"`
	RestoreSynced bool   `json:"restore_synced"`
	RestoreToken  string `json:"restore_token,omitempty"`
}

type AdminWebRestorePreview struct {
	Nonce     string           `json:"nonce"`
	CreatedAt string           `json:"created_at"`
	App       string           `json:"app"`
	DB        string           `json:"db"`
	Rows      map[string]int64 `json:"rows"`
}
