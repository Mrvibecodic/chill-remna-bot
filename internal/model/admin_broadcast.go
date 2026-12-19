package model

import "strconv"

// AdminBroadcastDraft — рассылка из веб-админки до предпросмотра: текст с
// разметкой Telegram, группы получателей, картинка и кнопка-ссылка.
type AdminBroadcastDraft struct {
	Text       string
	Segments   []string
	ButtonText string
	ButtonURL  string
	Image      []byte
}

// Причины, по которым сообщение из веб-админки не принято.
const (
	MessageEmpty     = "empty"
	MessageTooLong   = "too_long"
	MessageBadButton = "bad_button"
	MessageBadURL    = "bad_url"
	MessageBadImage  = "bad_image"
)

// MessageRefusal — отказ с причиной, которую веб показывает словами. Limit —
// предел длины текста для MessageTooLong.
type MessageRefusal struct {
	Code  string
	Limit int
}

func (e MessageRefusal) Error() string {
	if e.Limit > 0 {
		return "message refused: " + e.Code + " " + strconv.Itoa(e.Limit)
	}
	return "message refused: " + e.Code
}
