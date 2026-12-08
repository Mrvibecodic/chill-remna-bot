package app

import (
	"context"
	"errors"
	"html"
	"strconv"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// errMaxLen — предел на текст ошибки панели в сообщении админу. Через
// escapeName их гнать нельзя: он режет по 48 символов (это эскейпер ИМЁН) и
// обрубает диагностику ровно там, где она нужна, — вплоть до разрыва тега.
const errMaxLen = 300

func escapeErr(err error) string {
	return html.EscapeString(clipRunes(strings.TrimSpace(err.Error()), errMaxLen, "…"))
}

// Действия админа по отчёту торрент-блокера. Всё, что тут делается, идёт в
// панель: снятие блокировки — через Executor плагинов, исключение
// пользователя — правкой torrentBlocker.ignoreLists.userId в конфигах плагинов.
// Отключение подписки отдельной кнопки не имеет: отчёт ведёт в готовый
// сценарий usr:block, где админ выбирает, что именно блокировать.

// torrentUnblockIP снимает блокировку адреса на всех подключённых нодах.
// Раз блокировка снята раньше срока, ждать тикера нельзя: записи журнала по
// этому адресу закрываются сразу, а пользователю уходит «блокировка снята».
func (a *App) torrentUnblockIP(ctx context.Context, chatID int64, ip string) {
	lang := a.lang(chatID)
	ip = strings.TrimSpace(ip)
	panel := a.panelClient()
	if panel == nil {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.notify(ctx, chatID, i18n.T(lang, "torj.no_panel"))
		return
	}
	err := a.AdminWebTorrentUnblock(ctx, ip)
	if errors.Is(err, model.ErrTorrentUnblockPartial) {
		setTelegramAuditStatus(ctx, telegramAuditPartial)
		a.notify(ctx, chatID, i18n.T(lang, "torj.unb_partial", escapeName(ip)))
		return
	}
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.log.Warn("торрент-блокер: снятие блокировки", "ip", ip, "err", err)
		a.notify(ctx, chatID, i18n.T(lang, "torj.unb_fail", escapeErr(err)))
		return
	}
	a.log.Info("торрент-блокер: блокировка снята вручную", "ip", ip)
	a.notify(ctx, chatID, i18n.T(lang, "torj.unb_ok", escapeName(ip)))
}

// closeTorrentBlocks закрывает записи журнала по адресу и уведомляет людей —
// иначе тикер прислал бы «блокировка снята» ещё раз в исходный срок, когда это
// уже неправда. Решение о самой отправке принимает общий deliverUnblocks.
func (a *App) closeTorrentBlocks(ctx context.Context, ip string) bool {
	st := a.storeRef()
	if st == nil {
		return false
	}
	pending, err := st.PendingTorrentUnblocksByIP(ctx, ip)
	if err != nil {
		a.log.Warn("торрент-блокер: выборка записей по IP", "err", err)
		return false
	}
	return a.deliverUnblocks(ctx, st, pending, false)
}

// torrentIgnoreUser добавляет пользователя панели в исключения торрент-блокера
// во всех конфигах плагинов, где эта секция есть.
func (a *App) torrentIgnoreUser(ctx context.Context, chatID int64, arg string) {
	lang := a.lang(chatID)
	uid, err := strconv.ParseInt(strings.TrimSpace(arg), 10, 64)
	if err != nil || uid <= 0 {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.notify(ctx, chatID, i18n.T(lang, "torj.ign_bad_id"))
		return
	}
	panel := a.panelClient()
	if panel == nil {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.notify(ctx, chatID, i18n.T(lang, "torj.no_panel"))
		return
	}
	changed, already, err := a.AdminWebTorrentIgnore(ctx, uid)
	switch {
	case err != nil && changed > 0:
		setTelegramAuditStatus(ctx, telegramAuditPartial)
		// Часть конфигов уже изменена — молчать об этом нельзя, иначе админ
		// решит, что не применилось ничего.
		a.log.Warn("торрент-блокер: исключение применено частично", "user_id", uid, "configs", changed, "err", err)
		a.notify(ctx, chatID, i18n.T(lang, "torj.ign_partial", changed, escapeErr(err)))
	case err != nil:
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.log.Warn("торрент-блокер: исключение пользователя", "user_id", uid, "err", err)
		a.notify(ctx, chatID, i18n.T(lang, "torj.ign_fail", escapeErr(err)))
	case already:
		setTelegramAuditStatus(ctx, telegramAuditOK)
		a.notify(ctx, chatID, i18n.T(lang, "torj.ign_already", uid))
	case changed == 0:
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.notify(ctx, chatID, i18n.T(lang, "torj.ign_none"))
	default:
		setTelegramAuditStatus(ctx, telegramAuditOK)
		a.log.Info("торрент-блокер: пользователь в исключениях", "user_id", uid, "configs", changed)
		a.notify(ctx, chatID, i18n.T(lang, "torj.ign_ok", uid, changed))
	}
}
