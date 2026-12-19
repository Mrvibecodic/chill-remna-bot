package model

const (
	StarsRefundOffered     = "refund_offer"
	StarsRefundStarted     = "refund_started"
	StarsRefundRateLimited = "refund_rate_limited"
	StarsRefundCompleted   = "refunded"
)

// PaymentCommentPackManual — отметка отказа по невыданному пакету трафика,
// стоимость которого не вернулась на баланс. Такая запись закрывает повторную
// выдачу, но не возврат звёзд: деньги по ней администратор возвращает сам.
const PaymentCommentPackManual = "pack_manual"

type AdminStarsRefundOffer struct {
	UserID    string `json:"user_id"`
	ChargeID  string `json:"charge_id"`
	Amount    int    `json:"amount"`
	CreatedAt string `json:"created_at"`
	Uncertain bool   `json:"uncertain"`
}
