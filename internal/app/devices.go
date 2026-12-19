package app

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/remnawave"
	"remnabot/internal/web"
)

// onDevices handles the user-facing "reset all devices" flow reachable from the
// "My subscription" screen. Confirming rotates the user's proxy credentials on
// the panel, which disconnects every currently connected device. The user then
// has to refresh their subscription on the devices they want to keep, otherwise
// nothing will connect.
func (a *App) onDevices(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	switch val {
	case "list":
		a.showDevices(ctx, chatID)
	case "reset":
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "dev.reset_confirm"), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "dev.btn_reset_yes"), "dev:confirm")},
			navBack(lang, "menu:mysubs"),
		})
	case "confirm":
		// Отказ — тем же экраном, что и успех: отдельным уведомлением он
		// оставался в чате с двумя кнопками «Главная».
		if found, err := a.resetUserDevices(ctx, chatID); err != nil || !found {
			a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "dev.fail"), [][]models.InlineKeyboardButton{
				navBack(lang, "menu:mysubs"),
			})
			return
		}
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "dev.done"), [][]models.InlineKeyboardButton{
			navBack(lang, "menu:mysubs"),
		})
	}
}

// showDevices — отдельный экран со списком подключённых устройств.
//
// Отдельный он не для красоты: на экране подписки список живёт подписью под
// баннером, а она кончается на 1000 знаках, и у человека с десятком устройств
// хвост обрезался. Здесь картинки нет, сообщение — обычное (лимит 4096), а
// если и в него не влезает, список уходит несколькими сообщениями.
func (a *App) showDevices(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	panel := a.panelClient()
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "dev.btn_reset"), "dev:reset")},
		navBack(lang, "menu:mysubs"),
	}
	if panel == nil {
		a.sendKB(ctx, chatID, i18n.T(lang, "dev.list_empty"), rows)
		return
	}
	info, ok := panel.DevicesByTelegramID(ctx, chatID)
	cfg := a.devicesConfig()
	if !ok || !cfg.Show() || len(info.List) == 0 {
		a.sendKB(ctx, chatID, i18n.T(lang, "dev.list_empty"), rows)
		return
	}
	info = a.withHwidDefault(ctx, info)
	val := strconv.Itoa(info.Used)
	if info.HasLimit {
		val += " / " + strconv.Itoa(info.Limit)
	}
	head := i18n.T(lang, "dev.list_title", val)
	lines := make([]string, 0, len(info.List))
	for _, d := range info.List {
		lines = append(lines, deviceLine(lang, d, cfg))
	}
	parts := devicePages(head, lines, i18n.T(lang, "dev.list_note"))
	a.sendKBParts(ctx, chatID, parts, rows)
}

// devicePages нарезает список на сообщения по границам устройств: разрыв
// посреди строки оставил бы незакрытый тег, и Telegram отверг бы разметку
// целиком. Приписка идёт в конец последней части.
func devicePages(head string, lines []string, note string) []string {
	const budget = 3500
	var parts []string
	cur := head
	for _, line := range lines {
		add := "\n\n" + line
		if len([]rune(cur+add)) > budget && cur != head {
			parts = append(parts, cur)
			cur = line
			continue
		}
		if cur == head {
			cur += "\n\n" + line
			continue
		}
		cur += add
	}
	if note != "" {
		if len([]rune(cur+"\n\n"+note)) > budget {
			parts = append(parts, cur)
			cur = note
		} else {
			cur += "\n\n" + note
		}
	}
	return append(parts, cur)
}

// MiniResetDevices resets the caller's own devices from the Mini App or the web
// cabinet. The caller is always the authenticated user, so there is no
// cross-user access.
func (a *App) MiniResetDevices(ctx context.Context, tgID int64) web.MiniActionDTO {
	if a.panelClient() == nil {
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.panel_down"))}
	}
	found, err := a.resetUserDevices(ctx, tgID)
	if err != nil {
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.dev_reset_fail"))}
	}
	if !found {
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.no_sub"))}
	}
	return web.MiniActionDTO{OK: true}
}

// resetUserDevices отключает все устройства пользователя: меняет ключи и
// снимает регистрации HWID у основной и доп-подписки — общая операция
// мини-аппа, кабинета и веб-админки. Несработавшая очистка HWID повторяется в
// фоне и отказом не считается: ключи уже сменились. found=false — учётки в
// панели нет.
func (a *App) resetUserDevices(ctx context.Context, tgID int64) (found bool, err error) {
	panel := a.panelClient()
	if panel == nil {
		return false, errors.New("panel unavailable")
	}
	res, found, err := panel.ResetDevicesByTelegramID(ctx, tgID)
	if err != nil {
		a.log.Warn("reset devices failed", "tg", tgID, "err", err)
		return found, err
	}
	if !found {
		return false, nil
	}
	if res.HwidErr != nil {
		a.log.Warn("reset devices: HWID delete-all failed; keys rotated, retrying in background", "tg", tgID, "err", res.HwidErr)
		a.clearHwidInBackground(tgID, res.Ref)
	}
	// The add-on subscription holds registrations for the same devices, so the
	// reset must cover it too: otherwise the freed slots and the rotated keys
	// only apply to half of what the client actually uses.
	a.resetAddSubDevices(ctx, tgID)
	a.invalidateSubCache(tgID)
	return true, nil
}

// hwidBackgroundBudget bounds a background HWID-cleanup retry so a permanently
// unreachable panel can't leave a goroutine spinning forever.
const hwidBackgroundBudget = 15 * time.Minute

// clearHwidInBackground keeps retrying the HWID delete-all for a user after the
// synchronous attempts in ResetDevicesByTelegramID were exhausted, until it
// succeeds or the budget runs out. Deduped per user so repeated resets don't
// stack goroutines. Best-effort: the reset itself already succeeded (keys were
// rotated); this only frees the leftover device slots.
func (a *App) clearHwidInBackground(tgID int64, ref remnawave.UserRef) {
	if ref.Empty() {
		return
	}
	key := ref.Key()
	a.hwidMu.Lock()
	if a.hwidRetrying == nil {
		a.hwidRetrying = map[string]bool{}
	}
	if a.hwidRetrying[key] {
		a.hwidMu.Unlock()
		return
	}
	a.hwidRetrying[key] = true
	a.hwidMu.Unlock()

	go func() {
		defer func() {
			a.hwidMu.Lock()
			delete(a.hwidRetrying, key)
			a.hwidMu.Unlock()
			if r := recover(); r != nil {
				a.log.Error("hwid background retry panicked", "tg", tgID, "err", r)
			}
		}()
		panel := a.panelClient()
		if panel == nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), hwidBackgroundBudget)
		defer cancel()
		if err := panel.DeleteAllHwidUntil(ctx, ref); err != nil {
			a.log.Warn("hwid delete-all gave up after background retries", "tg", tgID, "err", err)
			return
		}
		a.log.Info("hwid delete-all succeeded on background retry", "tg", tgID)
		a.invalidateSubCache(tgID)
	}()
}
