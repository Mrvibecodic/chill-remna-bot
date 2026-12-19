package model

import "errors"

// ErrMenuButtonGone — кнопки уже нет; ErrMenuButtonsFull — кнопок предельное число.
var (
	ErrMenuButtonGone  = errors.New("menu button gone")
	ErrMenuButtonsFull = errors.New("menu buttons full")
)

// AdminMenuButtons — свои кнопки главного меню для веба.
type AdminMenuButtons struct {
	Top     bool         `json:"top"`
	Items   []MenuButton `json:"items"`
	Max     int          `json:"max"`
	TextMax int          `json:"text_max"`
}

// AdminMenuButtonChange — правка своей кнопки из веба: заданы только
// меняемые поля.
type AdminMenuButtonChange struct {
	Text     *string `json:"text"`
	URL      *string `json:"url"`
	Kind     *string `json:"kind"`
	Audience *string `json:"audience"`
	Style    *string `json:"style"`
	Hidden   *bool   `json:"hidden"`
	SameRow  *bool   `json:"same_row"`
}

// AdminMenuButtonError — отказ по содержимому: Code — короткий код причины
// (bad_text, bad_url, bad_webapp_http, bad_webapp_tg, kind_need_https,
// bad_icon, icon_rejected).
type AdminMenuButtonError struct{ Code string }

func (e AdminMenuButtonError) Error() string { return "menu button: " + e.Code }
