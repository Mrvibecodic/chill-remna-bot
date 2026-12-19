package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Доступность способов оплаты по местам: Telegram (чат и мини-апп) и сайт
// (веб-кабинет). Галочки решают только, показать ли кнопку и выставить ли
// новый счёт. Всё, что идёт после счёта (вебхуки, сверки, проверка Stars
// перед списанием, чек перевода, автопродление), их не читает: счёт,
// выставленный до снятия галочки, обязан дойти до подписки.

const (
	payPlaceTG  = "tg"
	payPlaceWeb = "web"
)

// payAccessLocked — способ не снят с места. Stars на сайте не бывает: в
// браузере звёздами не заплатить. Вызывать под a.mu.
func payAccessLocked(c *model.BotConfig, method string, web bool) bool {
	if web && method == model.PayMethodStars {
		return false
	}
	if c == nil {
		return true
	}
	off := c.PayAccess.TelegramOff
	if web {
		off = c.PayAccess.WebOff
	}
	return !slices.Contains(off, method)
}

// payShown — то же, с замком.
func (a *App) payShown(method string, web bool) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return payAccessLocked(a.botCfg, method, web)
}

// payPlaceMethods — способы, которые можно снять с места: включённые, в
// порядке экрана «Способы оплаты».
func (a *App) payPlaceMethods(web bool) []string {
	var out []string
	for _, m := range payMethodOrder {
		if web && m == model.PayMethodStars {
			continue
		}
		if a.methodEnabled(m) {
			out = append(out, m)
		}
	}
	return out
}

func (a *App) onPayAccess(ctx context.Context, chatID int64, val string) {
	action, arg, _ := strings.Cut(val, ":")
	switch action {
	case "home":
		a.showPayAccess(ctx, chatID)
	case "p":
		a.showPayPlace(ctx, chatID, arg)
	case "t":
		place, method, _ := strings.Cut(arg, ":")
		a.togglePayAccess(ctx, chatID, place, method)
	}
}

// showPayAccess — «Способы оплаты → Доступность»: выбор места.
func (a *App) showPayAccess(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.sendKBSection(ctx, chatID, assets.SectionBuySubscription, i18n.T(lang, "pacc.title"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "pacc.btn_tg"), "pacc:p:"+payPlaceTG), btn(i18n.T(lang, "pacc.btn_web"), "pacc:p:"+payPlaceWeb)},
		navBack(lang, "menu:paymethods"),
	})
}

// showPayPlace — способы одного места с галочками.
func (a *App) showPayPlace(ctx context.Context, chatID int64, place string) {
	if place != payPlaceTG && place != payPlaceWeb {
		a.showPayAccess(ctx, chatID)
		return
	}
	lang := a.lang(chatID)
	web := place == payPlaceWeb
	var rows [][]models.InlineKeyboardButton
	shown := 0
	for _, m := range a.payPlaceMethods(web) {
		mark := "❌ "
		if a.payShown(m, web) {
			mark = "✅ "
			shown++
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(mark+i18n.T(lang, "paym."+m), "pacc:t:"+place+":"+m)})
	}
	rows = append(rows, navBack(lang, "pacc:home"))
	key := "pacc.place_tg"
	if web {
		key = "pacc.place_web"
	}
	text := i18n.T(lang, key)
	if shown == 0 {
		text += "\n\n" + i18n.T(lang, "pacc.none")
	}
	a.sendKBSection(ctx, chatID, assets.SectionBuySubscription, text, rows)
}

func (a *App) togglePayAccess(ctx context.Context, chatID int64, place, method string) {
	if !validPayAccess(place, method) {
		a.showPayAccess(ctx, chatID)
		return
	}
	if err := a.setPayAccess(ctx, place, method, nil); err != nil {
		a.log.Warn("доступность способов оплаты не сохранена", "err", err)
	}
	a.showPayPlace(ctx, chatID, place)
}

func validPayAccess(place, method string) bool {
	return (place == payPlaceTG || place == payPlaceWeb) && slices.Contains(payMethodOrder, method) && !(place == payPlaceWeb && method == model.PayMethodStars)
}

// setPayAccess saves before publishing; nil toggles the current value for Telegram.
func (a *App) setPayAccess(ctx context.Context, place, method string, enabled *bool) error {
	if !validPayAccess(place, method) {
		return errors.New("invalid payment access")
	}
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errors.New("storage unavailable")
	}
	raw, err := a.botCfg.SnapshotJSON()
	if err != nil {
		return err
	}
	cfg, err := model.ConfigFromJSON(raw)
	if err != nil || cfg == nil {
		return errors.New("configuration unavailable")
	}
	off := &cfg.PayAccess.TelegramOff
	if place == payPlaceWeb {
		off = &cfg.PayAccess.WebOff
	}
	i := slices.Index(*off, method)
	allow := i >= 0
	if enabled != nil {
		allow = *enabled
	}
	if allow && i >= 0 {
		*off = slices.Delete(*off, i, i+1)
	}
	if !allow && i < 0 {
		*off = append(*off, method)
	}
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.PayAccess = cfg.PayAccess
	return nil
}

func (a *App) AdminWebPayAccess(place string) ([]model.AdminWebPayAccessItem, error) {
	if place != payPlaceTG && place != payPlaceWeb {
		return nil, errors.New("invalid place")
	}
	web := place == payPlaceWeb
	items := make([]model.AdminWebPayAccessItem, 0)
	for _, method := range a.payPlaceMethods(web) {
		items = append(items, model.AdminWebPayAccessItem{Method: method, Enabled: a.payShown(method, web)})
	}
	return items, nil
}

func (a *App) AdminWebSetPayAccess(ctx context.Context, place, method string, enabled bool) error {
	return a.setPayAccess(ctx, place, method, &enabled)
}
