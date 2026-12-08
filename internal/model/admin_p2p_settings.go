package model

type AdminWebP2PSettings struct {
	Enabled    bool     `json:"enabled"`
	OpenForAll bool     `json:"open_for_all"`
	Rotate     bool     `json:"rotate"`
	Cards      []string `json:"cards"`
	Currency   *string  `json:"currency,omitempty"`
}
