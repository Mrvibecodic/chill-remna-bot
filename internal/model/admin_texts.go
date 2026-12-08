package model

type AdminWebTextItem struct {
	Key      string   `json:"key"`
	Section  string   `json:"section"`
	Where    string   `json:"where"`
	Text     string   `json:"text"`
	Default  string   `json:"default"`
	Custom   bool     `json:"custom"`
	Hideable bool     `json:"hideable"`
	Stale    bool     `json:"stale"`
	Broken   bool     `json:"broken"`
	Vars     []string `json:"vars"`
}
