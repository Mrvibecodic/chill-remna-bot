package app

import (
	"bytes"
	"context"
	"errors"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

// Список блокировок: администратор загружает txt с Telegram ID тех, кого не
// хочет видеть, — в том числе ещё ни разу не заходивших. Человек из списка
// при первом же обращении (чат, мини-апп, кабинет) блокируется в боте. Кроме
// тех, у кого в панели действует подписка: чужой список не должен отрезать
// своего клиента, решение по нему — за администратором.

const (
	// blocklistReasonMax — сколько знаков причины хранится.
	blocklistReasonMax = 200
	// blocklistShown — сколько уже зарегистрированных показывать кнопками.
	blocklistShown = 20
)

var (
	// blocklistLine — «ID», «ID # причина» и то же с другими разделителями.
	blocklistLine = regexp.MustCompile(`^(\d+)(?:$|[\s#,;:|]+(.*)$)`)
	// blocklistIDs — строка из одних ID.
	blocklistIDs = regexp.MustCompile(`^\d+(?:[\s,;]+\d+)*[\s,;]*$`)
)

// parseBlocklist разбирает txt: в строке Telegram ID и, после «#», причина.
// Пустые строки и строки-комментарии пропускаются молча, остальные без ID
// идут в skipped.
func parseBlocklist(data []byte) (entries []model.BlocklistEntry, skipped int) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	// Причину в чужой кодировке PostgreSQL не принял бы вместе со всем файлом.
	text := strings.ReplaceAll(strings.ToValidUTF8(string(data), ""), "\x00", "")
	add := func(raw, reason string) {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			skipped++
			return
		}
		entries = append(entries, model.BlocklistEntry{TelegramID: id, Reason: clipRunes(strings.TrimSpace(reason), blocklistReasonMax, "…")})
	}
	for line := range strings.FieldsFuncSeq(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if blocklistIDs.MatchString(line) {
			for _, raw := range strings.FieldsFunc(line, func(r rune) bool { return r < '0' || r > '9' }) {
				add(raw, "")
			}
			continue
		}
		m := blocklistLine.FindStringSubmatch(line)
		if m == nil {
			skipped++
			continue
		}
		add(m[1], m[2])
	}
	return entries, skipped
}

// importBlocklist — загрузка файла, общая для бота и веб-админки.
func (a *App) importBlocklist(ctx context.Context, data []byte) (model.BlocklistImport, error) {
	st := a.storeRef()
	if st == nil {
		return model.BlocklistImport{}, errStorageUnavailable
	}
	if len(data) > model.BlocklistMaxBytes {
		return model.BlocklistImport{}, model.ErrBlocklistTooBig
	}
	entries, skipped := parseBlocklist(data)
	// Себя администратор заблокировать не может.
	entries = slices.DeleteFunc(entries, func(e model.BlocklistEntry) bool { return e.TelegramID == a.cfg.AdminID })
	if len(entries) == 0 {
		return model.BlocklistImport{}, model.ErrBlocklistFile
	}
	res, err := st.ImportBlocklist(ctx, entries)
	if err != nil {
		return res, err
	}
	res.Skipped = skipped
	return res, nil
}

// blocklisted — человека не пускает список блокировок. Здесь же он блокируется
// в боте: появляется среди пользователей, где его можно разблокировать.
func (a *App) blocklisted(ctx context.Context, id int64) bool {
	if a.store == nil || id <= 0 || id == a.cfg.AdminID {
		return false
	}
	reason, listed, err := a.store.BlocklistReason(ctx, id)
	if err != nil || !listed {
		return false
	}
	if u, _ := a.store.GetUser(ctx, id); u != nil && u.Blocked {
		return true
	}
	if panel := a.panelClient(); panel != nil {
		pu, err := a.lookupPanelAccount(ctx, panel, id)
		if err != nil && pu == nil {
			// Панель не ответила: возможно, это платящий клиент. Пока пускаем,
			// решит следующее обращение — из списка он не убран.
			a.log.Warn("blocklist: проверка подписки", "tg_id", id, "err", err)
			return false
		}
		if pu != nil && pu.Status != remnawave.StatusDisabled && panelSubAlive(pu.ExpireAt) {
			a.spareBlocklisted(ctx, id, reason, pu.ExpireAt)
			return false
		}
	}
	if err := a.store.ApplyBlocklist(ctx, id); err != nil {
		a.log.Warn("blocklist: блокировка по списку", "tg_id", id, "err", err)
	} else if n, ok := ctx.Value(tgNameKey{}).(tgName); ok {
		a.rememberUser(ctx, id, n.username, n.firstName)
	}
	return true
}

// spareBlocklisted пропускает клиента с действующей подпиской: он уходит из
// списка, а администратор узнаёт о нём один раз, с кнопкой блокировки.
func (a *App) spareBlocklisted(ctx context.Context, id int64, reason, expireAt string) {
	// Мини-апп шлёт запросы пачкой: сообщает тот, кто убрал запись.
	removed, err := a.store.RemoveBlocklistID(ctx, id)
	if err != nil {
		a.log.Warn("blocklist: клиент с подпиской", "tg_id", id, "err", err)
		return
	}
	if !removed {
		return
	}
	a.log.Info("blocklist: не заблокирован, подписка действует", "tg_id", id, "reason", reason)
	label := a.userLabelByID(ctx, id)
	if n, ok := ctx.Value(tgNameKey{}).(tgName); ok {
		label = userLabel(&model.User{TelegramID: id, Username: n.username, FirstName: n.firstName})
	}
	if reason == "" {
		reason = "—"
	}
	lang := a.lang(a.cfg.AdminID)
	sid := strconv.FormatInt(id, 10)
	a.notifyKB(ctx, a.cfg.AdminID, i18n.T(lang, "bl.spared", label, html.EscapeString(reason), formatExpire(expireAt, lang)),
		[][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.block"), "usr:block:"+sid), btn(i18n.T(lang, "guard.btn_card"), "usr:view:"+sid)}})
}

// blockReason — причина из списка для карточки заблокированного.
func (a *App) blockReason(ctx context.Context, u *model.User) string {
	st := a.storeRef()
	if st == nil || !u.Blocked {
		return ""
	}
	reason, _, _ := st.BlocklistReason(ctx, u.TelegramID)
	return reason
}

// showBlocklist — экран списка: сколько в нём ID; пока он открыт, бот ждёт файл.
func (a *App) showBlocklist(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	n, err := a.store.CountBlocklist(ctx)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	ui := a.getUI(chatID)
	resetPendingInputs(ui)
	a.clearTextInput(ctx, chatID)
	ui.awaitBlocklist = true
	var rows [][]models.InlineKeyboardButton
	if n > 0 {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "bl.btn_clear"), "acc:blclear")})
	}
	rows = append(rows, navBack(lang, "menu:access"))
	a.sendUsrKB(ctx, chatID, i18n.T(lang, "bl.title", n), rows)
}

// handleBlocklistDoc принимает файл списка и показывает итог загрузки.
func (a *App) handleBlocklistDoc(ctx context.Context, m *models.Message) {
	chatID := m.Chat.ID
	lang := a.lang(chatID)
	back := [][]models.InlineKeyboardButton{navBack(lang, "acc:bl")}
	fail := func(text string) {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendUsrKB(ctx, chatID, text, back)
	}
	if m.Document.FileSize > model.BlocklistMaxBytes {
		fail(i18n.T(lang, "bl.too_big"))
		return
	}
	data, err := a.msg.Download(ctx, m.Document.FileID)
	if err != nil {
		a.log.Warn("blocklist: скачивание файла", "err", err)
		fail(i18n.T(lang, "bl.download_fail"))
		return
	}
	res, err := a.importBlocklist(ctx, data)
	switch {
	case errors.Is(err, model.ErrBlocklistFile):
		fail(i18n.T(lang, "bl.bad_file"))
		return
	case errors.Is(err, model.ErrBlocklistTooBig):
		fail(i18n.T(lang, "bl.too_big"))
		return
	case err != nil:
		a.log.Error("blocklist: запись списка", "err", err)
		fail(i18n.T(lang, "err.storage"))
		return
	}
	setTelegramAuditStatus(ctx, telegramAuditOK)
	text := i18n.T(lang, "bl.done", res.Added, res.Known, res.Skipped)
	var rows [][]models.InlineKeyboardButton
	if n := len(res.Registered); n > 0 {
		text += "\n\n" + i18n.T(lang, "bl.registered", n)
		for _, id := range res.Registered[:min(n, blocklistShown)] {
			label := strconv.FormatInt(id, 10)
			if u, _ := a.store.GetUser(ctx, id); u != nil {
				label = a.userButtonLabel(ctx, u)
			}
			rows = append(rows, []models.InlineKeyboardButton{btn(label, "usr:view:"+strconv.FormatInt(id, 10))})
		}
		if n > blocklistShown {
			text += "\n" + i18n.T(lang, "bl.registered_more", blocklistShown)
		}
	}
	a.sendUsrKB(ctx, chatID, text, append(rows, back...))
}

func (a *App) askClearBlocklist(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.sendUsrKB(ctx, chatID, i18n.T(lang, "bl.clear_ask"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "bl.btn_clear_ok"), "acc:blclearok")},
		navBack(lang, "acc:bl"),
	})
}

func (a *App) clearBlocklist(ctx context.Context, chatID int64) {
	_, err := a.AdminWebBlocklistClear(ctx)
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "err.storage"))
		return
	}
	a.showBlocklist(ctx, chatID)
}

// userBlockReasonLine — причина блокировки по списку в карточке бота.
func (a *App) userBlockReasonLine(ctx context.Context, lang string, u *model.User) string {
	reason := a.blockReason(ctx, u)
	if reason == "" {
		return ""
	}
	return "\n" + i18n.T(lang, "bl.reason", html.EscapeString(reason))
}

func (a *App) AdminWebBlocklist(ctx context.Context) (int, error) {
	st := a.storeRef()
	if st == nil {
		return 0, errStorageUnavailable
	}
	return st.CountBlocklist(ctx)
}

func (a *App) AdminWebBlocklistImport(ctx context.Context, data []byte) (model.AdminBlocklistImport, error) {
	res, err := a.importBlocklist(ctx, data)
	if err != nil {
		return model.AdminBlocklistImport{}, err
	}
	out := model.AdminBlocklistImport{Added: res.Added, Known: res.Known, Skipped: res.Skipped, Registered: []model.AdminUserRef{}}
	ref := a.userRefs(ctx, a.storeRef(), res.Registered)
	for _, id := range res.Registered {
		out.Registered = append(out.Registered, ref(id))
	}
	return out, nil
}

func (a *App) AdminWebBlocklistClear(ctx context.Context) (int64, error) {
	st := a.storeRef()
	if st == nil {
		return 0, errStorageUnavailable
	}
	return st.ClearBlocklist(ctx)
}
