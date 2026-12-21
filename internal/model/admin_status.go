package model

type AdminSystemStatus struct {
	Configured     bool           `json:"configured"`
	Database       string         `json:"database"`
	PanelMode      string         `json:"panel_mode"`
	Methods        string         `json:"methods"`
	PanelAvailable bool           `json:"panel_available"`
	PanelUsers     int            `json:"panel_users"`
	Resources      AdminResources `json:"resources"`
}
