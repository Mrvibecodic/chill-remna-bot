package app

import (
	"bytes"
	"context"
	"errors"
	"html"
	"os"
	"unicode/utf16"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"remnabot/internal/model"
	"remnabot/internal/web"
)

// Пределы Telegram: длина считается в единицах UTF-16 по тексту без разметки.
const (
	bcastTextMax    = 4096
	bcastCaptionMax = 1024
	// bcastImageMax — картинка рассылки.
	bcastImageMax = 5 << 20
)

// telegramPost — сообщение с необязательной картинкой и кнопками. FileID —
// картинка, уже загруженная в Telegram; без него загружается Image.
type telegramPost struct {
	Text   string
	FileID string
	Image  []byte
	Rows   [][]models.InlineKeyboardButton
}

// postResult — чем закончилась отправка. FileID — id картинки для следующих
// отправок; Plain — Telegram не принял разметку, ушёл текст без неё.
type postResult struct {
	ID     int
	FileID string
	Plain  bool
}

// SendPost отправляет telegramPost и отдаёт ошибку Telegram, как SendErr.
func (m botMessenger) SendPost(ctx context.Context, chatID int64, post telegramPost) (postResult, error) {
	if post.FileID == "" && len(post.Image) == 0 {
		id, plain, err := m.sendTextErr(ctx, chatID, post.Text, post.Rows, true)
		return postResult{ID: id, Plain: plain}, err
	}
	params := &bot.SendPhotoParams{ChatID: chatID, Caption: post.Text, ParseMode: models.ParseModeHTML, ProtectContent: protectedCtx(ctx)}
	if len(post.Rows) > 0 {
		params.ReplyMarkup = models.InlineKeyboardMarkup{InlineKeyboard: fitKeyboard(post.Rows)}
	}
	b := m.b
	if post.FileID == "" && m.up != nil {
		b = m.up
	}
	send := func() (msg *models.Message, err error) {
		err = m.sendWithRetry(ctx, func() (e error) {
			// Повтор после 429 читает картинку заново.
			if post.FileID != "" {
				params.Photo = &models.InputFileString{Data: post.FileID}
			} else {
				params.Photo = &models.InputFileUpload{Filename: "photo.jpg", Data: bytes.NewReader(post.Image)}
			}
			msg, e = b.SendPhoto(ctx, params)
			return e
		})
		return msg, err
	}
	var res postResult
	msg, err := send()
	if err != nil && htmlRejected(err) {
		params.ParseMode, params.Caption = "", stripHTMLTags(post.Text)
		res.Plain = true
		msg, err = send()
	}
	if err != nil {
		m.log.Warn("send post", "chat_id", chatID, "err", err)
		return postResult{}, err
	}
	res.ID, res.FileID = msg.ID, post.FileID
	if n := len(msg.Photo); n > 0 {
		res.FileID = msg.Photo[n-1].FileID
	}
	return res, nil
}

// bcastTextFits — влезает ли текст в сообщение Telegram.
func bcastTextFits(text string, limit int) error {
	plain := html.UnescapeString(stripHTMLTags(text))
	switch n := len(utf16.Encode([]rune(plain))); {
	case n == 0:
		return model.MessageRefusal{Code: model.MessageEmpty}
	case n > limit:
		return model.MessageRefusal{Code: model.MessageTooLong, Limit: limit}
	}
	return nil
}

// checkBroadcastDraft проверяет рассылку из веба и приводит адрес кнопки к
// виду, который примет Telegram.
func checkBroadcastDraft(d *model.AdminBroadcastDraft) error {
	limit := bcastTextMax
	if len(d.Image) > 0 {
		typ, ok := web.SniffImage(d.Image)
		if !ok || len(d.Image) > bcastImageMax || (typ != "image/png" && typ != "image/jpeg" && typ != "image/webp") {
			return model.MessageRefusal{Code: model.MessageBadImage}
		}
		limit = bcastCaptionMax
	}
	if err := bcastTextFits(d.Text, limit); err != nil {
		return err
	}
	if d.ButtonText == "" && d.ButtonURL == "" {
		return nil
	}
	label, ok := cleanMenuButtonText(d.ButtonText)
	if !ok {
		return model.MessageRefusal{Code: model.MessageBadButton, Limit: model.MenuButtonTextMax}
	}
	url, bad := normalizeMenuButtonURL(model.MenuButtonURL, d.ButtonURL)
	if bad != "" {
		return model.MessageRefusal{Code: model.MessageBadURL}
	}
	d.ButtonText, d.ButtonURL = label, url
	return nil
}

func linkButtonRows(text, url string) [][]models.InlineKeyboardButton {
	if text == "" || url == "" {
		return nil
	}
	return [][]models.InlineKeyboardButton{{{Text: text, URL: url}}}
}

// bcastImageFile — картинка идущей рассылки, пока она не загружена в Telegram:
// перезапуск бота до первой отправки не должен её потерять.
const bcastImageFile = "broadcast_image.bin"

func (a *App) readBcastImage() ([]byte, error) {
	path := a.bcastPath(bcastImageFile)
	if path == "" {
		return nil, errors.New("broadcast data directory unavailable")
	}
	return os.ReadFile(path)
}
