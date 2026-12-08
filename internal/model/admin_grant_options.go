package model

type AdminGrantOptions struct {
	Plans   []AdminGrantPlan `json:"plans"`
	Packs   []AdminGrantPack `json:"packs"`
	MaxDays int              `json:"max_days"`
	Refusal string           `json:"refusal,omitempty"`
}

type AdminGrantPlan struct {
	Code    string `json:"code"`
	Title   string `json:"title"`
	Traffic bool   `json:"traffic"`
	Months  []int  `json:"months"`
}

type AdminGrantPack struct {
	Plan string `json:"plan"`
	ID   string `json:"id"`
	GB   int    `json:"gb"`
}
