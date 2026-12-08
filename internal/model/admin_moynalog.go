package model

type AdminWebMoyNalog struct {
	Enabled     bool   `json:"enabled"`
	Login       string `json:"login"`
	PasswordSet bool   `json:"password_set"`
	ServiceName string `json:"service_name"`
}
