package app

import (
	"context"
	"errors"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
)

func (a *App) showSectionBanners(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	sections := assets.UserSections()
	rows := make([][]models.InlineKeyboardButton, 0, len(sections)+1)
	for _, sec := range sections {
		rows = append(rows, []models.InlineKeyboardButton{
			btn(assets.LabelByKey(sec.Key, lang), "sec:open:"+sec.Key),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{
		btn(i18n.T(lang, "btn.back"), "menu:iface"),
		btn(i18n.T(lang, "btn.home"), "menu:home"),
	})
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "banners.title"), rows)
}

func (a *App) onSectionBanner(ctx context.Context, chatID int64, val string) {
	action, key, _ := strings.Cut(val, ":")
	switch action {
	case "open":
		a.showSectionBanner(ctx, chatID, key)
	case "upload":
		a.askSectionBanner(ctx, chatID, key)
	case "reset":
		a.resetSectionBanner(ctx, chatID, key)
	case "cancel":
		a.getUI(chatID).awaitSectionBanner = ""
		a.showSectionBanner(ctx, chatID, key)
	}
}

func (a *App) showSectionBanner(ctx context.Context, chatID int64, section string) bool {
	lang := a.lang(chatID)
	label := assets.LabelByKey(section, lang)
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "banners.btn_upload"), "sec:upload:"+section)},
		{btn(i18n.T(lang, "banners.btn_reset"), "sec:reset:"+section)},
		{btn(i18n.T(lang, "btn.back"), "menu:welcome_sections"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	}
	caption := i18n.T(lang, "banners.section_caption", label)

	if !assets.Has(section) {
		a.sendKB(ctx, chatID, caption, rows)
		return false
	}

	var cached string
	var readErr error
	if st := a.storeRef(); st != nil {
		var ok bool
		var id string
		id, ok, readErr = st.LoadMediaFileID(ctx, section)
		if readErr == nil && ok {
			cached = id
		}
	}
	var messageID int
	var newFileID string
	var requestedImageShown bool
	embed := assets.Bytes(section)
	a.emit(ctx, chatID, func() int {
		if sender, ok := a.msg.(interface {
			sendPhotoCacheable(context.Context, int64, string, []byte, string, [][]models.InlineKeyboardButton) (int, string, bool)
		}); ok {
			messageID, newFileID, requestedImageShown = sender.sendPhotoCacheable(ctx, chatID, cached, embed, caption, rows)
		} else {
			messageID, newFileID = a.msg.SendPhotoCacheable(ctx, chatID, cached, embed, caption, rows)
			requestedImageShown = cached == "" || newFileID == "" || newFileID == cached
		}
		return messageID
	})
	if readErr == nil {
		a.keepSectionPhoto(ctx, section, cached, newFileID)
	}
	return readErr == nil && messageID != 0 && requestedImageShown
}

func (a *App) askSectionBanner(ctx context.Context, chatID int64, section string) {
	lang := a.lang(chatID)
	a.getUI(chatID).awaitSectionBanner = section
	label := assets.LabelByKey(section, lang)
	a.sendKB(ctx, chatID, i18n.T(lang, "banners.ask_upload", label), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.cancel"), "sec:cancel:"+section)},
	})
}

func (a *App) setSectionBannerFile(ctx context.Context, chatID int64, section, fileID string) {
	st := a.storeRef()
	if st == nil || !assets.IsUserSection(section) || fileID == "" {
		a.interfaceConfigSaved(ctx, chatID, errors.New("banner storage unavailable or invalid input"))
		return
	}
	a.finishSectionBannerEdit(ctx, chatID, section, st.SaveMediaFileID(ctx, section, fileID))
}

func (a *App) resetSectionBanner(ctx context.Context, chatID int64, section string) {
	a.finishSectionBannerEdit(ctx, chatID, section, a.AdminWebBannerReset(ctx, section))
}

func (a *App) finishSectionBannerEdit(ctx context.Context, chatID int64, section string, err error) {
	if err != nil {
		a.interfaceConfigSaved(ctx, chatID, err)
		return
	}
	status := telegramAuditOK
	if !a.showSectionBanner(ctx, chatID, section) {
		status = telegramAuditPartial
	}
	setTelegramAuditStatus(ctx, status)
}
