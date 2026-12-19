package model

type AdminUserSquads struct {
	Ref               string            `json:"ref"`
	Selected          []string          `json:"selected"`
	Available         map[string]string `json:"available"`
	External          *string           `json:"external,omitempty"`
	ExternalAvailable map[string]string `json:"external_available,omitempty"`
	ExternalKnown     bool              `json:"external_known"`
}
