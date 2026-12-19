package model

// Порядок топа рефералов.
const (
	ReferralTopInvited = "invited"
	ReferralTopPaid    = "paid"
	ReferralTopEarned  = "earned"
)

// ReferralTopRow — пригласивший и его итоги: сколько пришло по ссылке, сколько
// из них оплатили (без триала и выдачи админом), сколько ему начислено с
// платежей приглашённых (в копейках).
type ReferralTopRow struct {
	TelegramID int64
	Username   string
	FirstName  string
	Invited    int
	Paid       int
	Earned     int64
}

// AdminWebReferralTopRow — строка топа для веб-кабинета.
type AdminWebReferralTopRow struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email,omitempty"`
	Invited  int    `json:"invited"`
	Paid     int    `json:"paid"`
	Earned   string `json:"earned"`
}
