package model

type AdminWebUI struct {
	Design           string `json:"design"`
	Theme            string `json:"theme"`
	Name             string `json:"name"`
	Accent           string `json:"accent"`
	HideBest         bool   `json:"hide_best"`
	LogoURL          string `json:"logo_url"`
	LogoDarkURL      string `json:"logo_dark_url"`
	LogoUploaded     bool   `json:"logo_uploaded"`
	LogoDarkUploaded bool   `json:"logo_dark_uploaded"`
}
