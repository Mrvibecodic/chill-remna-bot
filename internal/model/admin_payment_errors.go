package model

type PaymentErrorCount struct {
	Method string `json:"method"`
	Stage  string `json:"stage"`
	Count  int    `json:"count"`
}

type PaymentErrorSummary struct {
	Days  int                 `json:"days"`
	Total int64               `json:"total"`
	Rows  int                 `json:"rows"`
	Items []PaymentErrorCount `json:"items"`
}
