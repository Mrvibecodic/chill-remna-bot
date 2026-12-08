package model

type AdminWebTributeLink struct {
	Plan    string   `json:"plan"`
	SubID   string   `json:"sub_id"`
	Name    string   `json:"name"`
	Periods []string `json:"periods"`
	URL     string   `json:"url"`
	Old     bool     `json:"old"`
}

type AdminWebTributeSubscription struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Currency string   `json:"currency"`
	Periods  []string `json:"periods"`
}
