package app

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/storage"
)

const (
	panelScanPageSize = 250
	panelScanMaxUsers = 10000
)

var errPanelUnlinkedLocalExpiry = model.ErrPanelUnlinkPartial

func (a *App) panelClient() *remnawave.Client {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.panel
}

// storeRef — хранилище под тем же замком, что и панель.
func (a *App) storeRef() storage.Storage {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.store
}

func (a *App) syncPanelAccount(ctx context.Context, chatID int64) bool {
	panel := a.panelClient()
	if panel == nil || a.store == nil {
		return false
	}
	if u, _ := a.store.GetUser(ctx, chatID); u != nil && (u.TrialUsedAt != "" || u.SubExpireAt != "") {
		return false
	}
	// Поиск занимается сразу и под замком: его зовут и чат, и запросы
	// мини-аппа и кабинета, и два одновременных входа запускали бы два полных
	// перебора панели.
	if !a.claimPanelSync(chatID) {
		return false
	}
	pu := a.findPanelAccount(ctx, panel, chatID)
	if pu == nil {
		// Аккаунт кабинета ищется дёшево, и итог зависит от подтверждения
		// почты: запомни мы пустой поиск, учётку не нашли бы до перезапуска,
		// а триал успел бы лечь поверх неё.
		if chatID < 0 {
			a.releasePanelSync(chatID)
		}
		return false
	}
	// Аккаунту кабинета telegramId не пишем: его id синтетический, панель
	// сохранила бы округлённое число. Учётку он находит по своей почте.
	if pu.TelegramID == 0 && chatID > 0 {
		if err := panel.LinkTelegramID(ctx, pu.Ref, chatID, false); err != nil {
			a.log.Warn("panel sync: link telegramId", "tg_id", chatID, "panel_ref", pu.Ref.Key(), "err", err)
		}
	}
	// Пока шёл перебор, человек мог взять триал или купить подписку в другой
	// поверхности — тогда найденный срок устарел и записывать его нельзя.
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(chatID, 10))]
	lk.Lock()
	if u, _ := a.store.GetUser(ctx, chatID); u != nil && (u.TrialUsedAt != "" || u.SubExpireAt != "") {
		lk.Unlock()
		return false
	}
	a.markPanelLinked(ctx, chatID, pu.ExpireAt)
	lk.Unlock()
	a.log.Info("panel sync: account linked", "tg_id", chatID, "panel_user", pu.Username, "panel_ref", pu.Ref.Key())
	return true
}

func (a *App) findPanelAccount(ctx context.Context, panel *remnawave.Client, chatID int64) *remnawave.PanelUser {
	pu, _ := a.lookupPanelAccount(ctx, panel, chatID)
	return pu
}

// lookupPanelAccount — как findPanelAccount, но «не нашли» отличается от
// «панель не ответила»: при nil с ошибкой учётка могла остаться незамеченной.
func (a *App) lookupPanelAccount(ctx context.Context, panel *remnawave.Client, chatID int64) (*remnawave.PanelUser, error) {
	pu, failed := panel.FindByTelegramID(ctx, chatID)
	if failed == nil && pu != nil {
		return pu, nil
	}
	// Аккаунт кабинета: его учётку находят только своё имя и почта, а их уже
	// проверил поиск выше. Перебор панели по цифрам синтетического id ловил бы
	// чужие учётки.
	if chatID < 0 {
		return nil, failed
	}
	// tg_<id> — наша схема имён, rs_<id> — схема remnashop: после переезда
	// аккаунты в панели остаются с его именами, и находить их по прямому
	// запросу дешевле, чем сканировать весь список.
	for _, prefix := range []string{"tg_", "rs_"} {
		pu, err := panel.FindByUsername(ctx, fmt.Sprintf("%s%d", prefix, chatID))
		if err == nil && pu != nil {
			return pu, nil
		}
		failed = errors.Join(failed, err)
	}
	pu, err := a.scanPanelByID(ctx, panel, chatID)
	if pu != nil {
		return pu, nil
	}
	return nil, errors.Join(failed, err)
}

func (a *App) scanPanelByID(ctx context.Context, panel *remnawave.Client, chatID int64) (*remnawave.PanelUser, error) {
	idStr := strconv.FormatInt(chatID, 10)
	var found *remnawave.PanelUser
	matches := 0
	for start := 0; start < panelScanMaxUsers; start += panelScanPageSize {
		users, total, err := panel.ListUsersPage(ctx, start, panelScanPageSize)
		if err != nil {
			a.log.Warn("panel sync: scan", "err", err)
			return nil, err
		}
		for i := range users {
			if usernameHasID(users[i].Username, idStr) {
				matches++
				if matches == 1 {
					u := users[i]
					found = &u
				}
			}
		}
		if len(users) == 0 || start+len(users) >= total {
			break
		}
	}
	if matches == 1 {
		return found, nil
	}
	if matches > 1 {
		a.log.Warn("panel sync: ambiguous username match, manual link required", "tg_id", chatID, "matches", matches)
	}
	return nil, nil
}

func usernameHasID(username, id string) bool {
	if id == "" {
		return false
	}
	idx := 0
	for {
		i := strings.Index(username[idx:], id)
		if i < 0 {
			return false
		}
		p := idx + i
		after := p + len(id)
		beforeOK := p == 0 || !isASCIIDigit(username[p-1])
		afterOK := after == len(username) || !isASCIIDigit(username[after])
		if beforeOK && afterOK {
			return true
		}
		idx = p + 1
	}
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }

func (a *App) markPanelLinked(ctx context.Context, chatID int64, expireAt string) {
	if a.store == nil {
		return
	}
	_ = a.store.UpsertUser(ctx, chatID)
	// Пустая карточка бывает двух разных видов. Человек, которому бот САМ
	// вернул неиспользованный пробный период, выглядит ровно как новичок — а
	// привязка ставит «триал использован» и восстанавливает просроченный
	// срок. Возврат отменялся бы молча, на первом же заходе в бота, ради
	// которого его и делали. Живой срок в панели — другое дело: подписка у
	// человека есть, и записать её надо.
	if !panelSubAlive(expireAt) && a.trialWasReturned(ctx, chatID) {
		a.log.Info("panel sync: возвращённый триал не отбираем", "tg_id", chatID)
		return
	}
	_ = a.store.SetTrialUsed(ctx, chatID, time.Now().UTC().Format(time.RFC3339))
	if expireAt != "" {
		_ = a.store.SetSubExpiry(ctx, chatID, expireAt, "paid")
	}
	a.invalidateSubCache(chatID)
}

// trialWasReturned — возвращал ли бот этому человеку пробный период.
//
// Ошибка чтения считается «да»: соврать в эту сторону значит не привязать
// панельную учётку лишний раз, а в обратную — молча отобрать выданный возврат.
func (a *App) trialWasReturned(ctx context.Context, chatID int64) bool {
	if a.store == nil {
		return false
	}
	n, err := a.store.TrialResets(ctx, chatID)
	if err != nil {
		a.log.Warn("panel sync: счётчик возвратов триала", "tg_id", chatID, "err", err)
		return true
	}
	return n > 0
}

// panelSubAlive — срок из панели ещё не истёк.
func panelSubAlive(expireAt string) bool {
	if expireAt == "" {
		return false
	}
	exp, err := time.Parse(time.RFC3339, expireAt)
	return err == nil && exp.After(time.Now().UTC())
}

func (a *App) adminLinkPanel(ctx context.Context, adminChat, uid int64, input string) {
	lang := a.lang(adminChat)
	panel := a.panelClient()
	if panel == nil || uid == 0 {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_fail", i18n.T(lang, "squads.no_panel")))
		return
	}
	pu, ok := a.resolvePanelInput(ctx, adminChat, panel, input)
	if !ok {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		return
	}
	err := a.linkPanelCore(ctx, panel, uid, pu)
	setTelegramAuditError(ctx, err)
	if err != nil {
		reason := html.EscapeString(err.Error())
		if conflict, ok := err.(*panelLinkConflict); ok {
			key := "user.link_has_own"
			if conflict.code == "email already linked" {
				key = "user.link_email_taken"
			}
			a.sendHome(ctx, adminChat, i18n.T(lang, key, escapeName(conflict.name)))
			return
		}
		if errors.Is(err, errPanelLinkAddon) {
			a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_addon", escapeName(pu.Username)))
			return
		}
		switch err.Error() {
		case "telegram owner differs":
			a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_busy", escapeName(pu.Username), pu.TelegramID))
			return
		case "email owner differs":
			if uid > 0 {
				a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_busy_owner", escapeName(pu.Username), a.userLabelByID(ctx, a.emailOwner(ctx, pu.Email))))
			} else {
				a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_busy_email", escapeName(pu.Username), escapeName(pu.Email)))
			}
			return
		case "email unavailable":
			reason = i18n.T(lang, "user.link_no_email")
		case "panel linked but email verification failed":
			setTelegramAuditStatus(ctx, telegramAuditPartial)
			reason = i18n.T(lang, "user.link_verify_fail")
		}
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_fail", reason))
		return
	}
	a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_done", escapeName(pu.Username), formatExpire(pu.ExpireAt, lang)))
}

// emailOwner — чей аккаунт кабинета находит учётку по этой почте (0 — ничей).
// Неподтверждённая почта учётку не находит (см. panelEmailFor) и не мешает.
func (a *App) emailOwner(ctx context.Context, email string) int64 {
	email = model.NormalizeEmail(email)
	if email == "" || a.store == nil {
		return 0
	}
	if wu, _ := a.store.GetWebUserByEmail(ctx, email); wu != nil && wu.VerifiedAt != "" {
		return wu.TgID
	}
	return 0
}

// resolvePanelInput находит учётку по тому, что ввёл админ. false — ответ
// админу уже отправлен.
func (a *App) resolvePanelInput(ctx context.Context, adminChat int64, panel *remnawave.Client, input string) (*remnawave.PanelUser, bool) {
	lang := a.lang(adminChat)
	pu, err := resolvePanelAccount(ctx, panel, input)
	if ambiguous, ok := err.(*panelInputAmbiguous); ok {
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_ambiguous", ambiguous.byID, ambiguous.byName))
		return nil, false
	}
	if err != nil {
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_fail", html.EscapeString(err.Error())))
		return nil, false
	}
	if pu == nil {
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.link_not_found"))
		return nil, false
	}
	return pu, true
}

// adminUnlinkTarget — учётка, которую можно отвязать от пользователя, или
// причина отказа (ключ текста).
func (a *App) adminUnlinkTarget(ctx context.Context, panel *remnawave.Client, uid int64) (*remnawave.PanelUser, string, error) {
	pu, err := panel.FindByTelegramID(ctx, uid)
	if err != nil {
		return nil, "", err
	}
	if pu == nil {
		return nil, "user.unlink_none", nil
	}
	if remnawave.IsBotUsername(pu.Username, uid) {
		return nil, "user.unlink_own", nil
	}
	return pu, "", nil
}

// adminUnlinkPanel отвязывает учётку панели от пользователя бота. В панели
// снимается только то, по чему бот её находит; учётка, срок и трафик остаются.
// В боте стирается срок подписки.
func (a *App) adminUnlinkPanel(ctx context.Context, adminChat, uid int64) {
	lang := a.lang(adminChat)
	panel := a.panelClient()
	if panel == nil || uid == 0 {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.unlink_fail", i18n.T(lang, "squads.no_panel")))
		return
	}
	pu, reason, err := a.adminUnlinkTarget(ctx, panel, uid)
	if err != nil {
		setTelegramAuditError(ctx, err)
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.unlink_fail", html.EscapeString(err.Error())))
		return
	}
	if reason != "" {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, adminChat, i18n.T(lang, reason))
		return
	}
	// Подтверждали другую учётку (или кнопку нажали из старого сообщения) —
	// показываем, что отвяжется сейчас, и просим подтвердить заново.
	ui := a.getUI(adminChat)
	if ui.unlinkUID != uid || ui.unlinkRef != pu.Ref.Key() {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.askUnlinkPanel(ctx, adminChat, uid)
		return
	}
	ui.unlinkUID, ui.unlinkRef = 0, ""
	err = a.unlinkPanelCore(ctx, panel, uid, pu)
	if errors.Is(err, errPanelUnlinkedLocalExpiry) {
		setTelegramAuditStatus(ctx, telegramAuditPartial)
	} else {
		setTelegramAuditError(ctx, err)
	}
	if errors.Is(err, errPanelUnlinkedLocalExpiry) {
		// Учётка уже отвязана в панели: это не отказ, повторять нечего.
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.unlink_partial", escapeName(pu.Username), html.EscapeString(err.Error())))
		return
	}
	if err != nil {
		a.sendHome(ctx, adminChat, i18n.T(lang, "user.unlink_fail", html.EscapeString(err.Error())))
		return
	}
	a.sendHome(ctx, adminChat, i18n.T(lang, "user.unlink_done", escapeName(pu.Username)))
}

// unlinkPanelCore performs the shared side effects after the caller has checked
// that the target still matches the account confirmed by the administrator.
func (a *App) unlinkPanelCore(ctx context.Context, panel *remnawave.Client, uid int64, pu *remnawave.PanelUser) error {
	// Telegram ID снимается у Telegram-пользователя и мусорный — у аккаунта
	// кабинета; почта — если это почта самого пользователя: после привязки
	// Telegram к аккаунту кабинета в учётке остаются обе.
	clearTG := uid > 0 || pu.TelegramID < 0
	clearEmail := pu.Email != "" && strings.EqualFold(strings.TrimSpace(pu.Email), a.userEmail(ctx, uid))
	if err := panel.UnlinkUser(ctx, pu.Ref, clearTG, clearEmail, pu.Tag == remnawave.BotTag); err != nil {
		return err
	}
	a.claimPanelSync(uid)
	var localErr error
	if a.store != nil {
		// Автопривязка снова нашла бы учётку только по цифрам id в её имени —
		// только тогда и нужна отметка о триале. Остальным её не ставим: у
		// кого-то она снята возвратом триала.
		if uid > 0 && usernameHasID(pu.Username, strconv.FormatInt(uid, 10)) {
			if u, _ := a.store.GetUser(ctx, uid); u != nil && u.TrialUsedAt == "" {
				_ = a.store.SetTrialUsed(ctx, uid, time.Now().UTC().Format(time.RFC3339))
			}
		}
		if err := a.store.SetSubExpiry(ctx, uid, "", ""); err != nil {
			a.log.Warn("panel sync: срок после отвязки не стёрт", "tg_id", uid, "err", err)
			localErr = err
		}
	}
	a.invalidateSubCache(uid)
	a.log.Info("panel sync: manual unlink", "tg_id", uid, "panel_user", pu.Username, "panel_ref", pu.Ref.Key())
	if localErr != nil {
		return fmt.Errorf("%w: %w", errPanelUnlinkedLocalExpiry, localErr)
	}
	return nil
}

// firstErr returns the first non-nil error, so a lookup that failed on both
// paths still reports something to the admin.
func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// looksLikeUserID matches the numeric user id used by panel 3.0.0+.
func looksLikeUserID(s string) bool {
	if s == "" || len(s) > 19 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func looksLikeUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// claimPanelSync занимает поиск аккаунта в панели для пользователя: true —
// поиск ещё не делался в этом процессе и теперь за вызывающим.
func (a *App) claimPanelSync(chatID int64) bool {
	ui := a.getUI(chatID)
	a.mu.Lock()
	defer a.mu.Unlock()
	if ui.panelSyncDone {
		return false
	}
	ui.panelSyncDone = true
	return true
}

func (a *App) releasePanelSync(chatID int64) {
	ui := a.getUI(chatID)
	a.mu.Lock()
	ui.panelSyncDone = false
	a.mu.Unlock()
}
