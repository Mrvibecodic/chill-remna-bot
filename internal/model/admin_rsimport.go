package model

type AdminWebRSPlan struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Deleted        bool     `json:"deleted"`
	Subscriptions  int      `json:"subscriptions"`
	TrafficGB      int      `json:"traffic_gb"`
	Devices        int      `json:"devices"`
	Strategy       string   `json:"strategy"`
	InternalSquads []string `json:"internal_squads"`
	ExternalSquad  string   `json:"external_squad"`
}
type AdminWebRSPreview struct {
	Nonce       string           `json:"nonce"`
	TotalUsers  int              `json:"total_users"`
	Users       int              `json:"users"`
	SkippedWeb  int              `json:"skipped_web"`
	WithSub     int              `json:"with_sub"`
	TrialSubs   int              `json:"trial_subs"`
	NoPlanSubs  int              `json:"no_plan_subs"`
	WithBalance int              `json:"with_balance"`
	Referrals   int              `json:"referrals"`
	Promos      int              `json:"promos"`
	Payments    int              `json:"payments"`
	Warnings    []string         `json:"warnings"`
	Plans       []AdminWebRSPlan `json:"plans"`
}
