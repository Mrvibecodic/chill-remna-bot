package model

type AdminWebUpdates struct {
	Enabled       bool   `json:"enabled"`
	Channel       string `json:"channel"`
	ChannelChosen bool   `json:"channel_chosen"`
}

type AdminWebUpdateCheck struct {
	Current  string   `json:"current"`
	Latest   string   `json:"latest"`
	UpToDate bool     `json:"up_to_date"`
	Changes  []string `json:"changes"`
}
