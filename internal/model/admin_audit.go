package model

type AdminWebAnalyticsPeriod struct {
	From         string  `json:"from"`
	To           string  `json:"to"`
	Payments     int     `json:"payments"`
	Payers       int     `json:"payers"`
	Revenue      float64 `json:"revenue_rub"`
	InvalidDates int     `json:"invalid_dates"`
}

type AdminAuditEntry struct {
	ID        string `json:"id"`
	ActorID   string `json:"actor_id"`
	Source    string `json:"source"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	Status    int    `json:"status"`
	CreatedAt string `json:"created_at"`
}
