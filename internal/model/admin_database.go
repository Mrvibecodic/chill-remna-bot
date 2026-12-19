package model

type AdminReconfigure struct {
	Expected          string      `json:"expected"`
	Kind              string      `json:"kind"`
	DSN               string      `json:"dsn"`
	Confirm           bool        `json:"confirm"`
	ProvisionPostgres bool        `json:"provision_postgres"`
	Panel             PanelConfig `json:"panel"`
}

type AdminDatabaseStatus struct {
	Kind                       string `json:"kind"`
	Stage                      string `json:"stage"`
	PostgresConfigured         bool   `json:"postgres_configured"`
	PostgresProvisionAvailable bool   `json:"postgres_provision_available"`
}
