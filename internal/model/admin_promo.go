package model

import "errors"

// ErrPromoNotFound — кода уже нет (удалён в боте или другой вкладке).
var ErrPromoNotFound = errors.New("promo code not found")

// AdminPromoUse — одна активация кода в вебе.
type AdminPromoUse struct {
	TelegramID int64  `json:"telegram_id"`
	CreatedAt  string `json:"created_at"`
	Source     string `json:"source"`
	// User — кто активировал, с именем.
	User AdminUserRef `json:"user"`
}

// AdminPromoUses — страница истории активаций кода.
type AdminPromoUses struct {
	Code     string          `json:"code"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	Total    int             `json:"total"`
	Items    []AdminPromoUse `json:"items"`
}
