package model

type AdminClientPreview struct {
	UserID      string                    `json:"user_id"`
	Caption     string                    `json:"caption"`
	Rows        [][]string                `json:"rows"`
	Consent     bool                      `json:"consent"`
	Image       bool                      `json:"image"`
	ImageURL    string                    `json:"image_url,omitempty"`
	PlansButton *AdminClientPreviewButton `json:"plans_button,omitempty"`
}

type AdminClientPreviewButton struct {
	Row    int `json:"row"`
	Column int `json:"column"`
}

type AdminClientPreviewPlans struct {
	Items   []AdminClientPreviewPlan `json:"items"`
	Message string                   `json:"message,omitempty"`
}

type AdminClientPreviewPlan struct {
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Terms       string   `json:"terms,omitempty"`
	Prices      []string `json:"prices"`
}
