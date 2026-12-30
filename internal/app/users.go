package app

import (
	"context"
	"errors"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

const usersPageSize = 8

func (a *App) rememberUser(ctx context.Context, chatID int64, username, firstName string) {
	if a.store == nil || (username == "" && firstName == "") {
		return
	}
	_ = a.store.SetUserInfo(ctx, chatID, username, firstName)
}

// tgNameKey — имя из Telegram для строки новичка, которую заводит гашение
// приглашения или реф-ссылки (см. newUserRow).
type tgNameKey struct{}

type tgName struct{ username, firstName string }

func withTGName(ctx context.Context, username, firstName string) context.Context {
	return context.WithValue(ctx, tgNameKey{}, tgName{username, firstName})
}

// newUserRow заводит строку новичка и сразу пишет его имя, если оно известно
// (вход из чата). rememberUser в начале обработки строку не создаёт, и без
// этого уведомление админу о входе показывало бы голый ID.
func (a *App) newUserRow(ctx context.Context, chatID int64) error {
	if err := a.store.UpsertUser(ctx, chatID); err != nil {
		return err
	}
	if n, ok := ctx.Value(tgNameKey{}).(tgName); ok {
		a.rememberUser(ctx, chatID, n.username, n.firstName)
	}
	return nil
}

func (a *App) userBlocked(ctx context.Context, chatID int64) bool {
	if chatID == a.cfg.AdminID || a.store == nil {
		return false
	}
	u, err := a.store.GetUser(ctx, chatID)
	if err == nil && u != nil && u.Blocked {
		return true
	}
	return a.blocklisted(ctx, chatID)
}

func (a *App) denyAccess(ctx context.Context, chatID int64, isAdmin bool) bool {
	if isAdmin {
		return false
	}
	if a.userBlocked(ctx, chatID) {
		a.send(ctx, chatID, i18n.T(a.lang(chatID), "user.you_blocked"))
		return true
	}
	// Режим публичности: «публично» пускает всех, «по приглашениям» и «белый
	// список» — только тех, кому доступ уже выдан (приглашение выдаёт тот же
	// флаг, поэтому смена режима никого не выкидывает).
	switch a.accessMode() {
	case model.AccessInvite:
		if a.store != nil && !a.accessGranted(ctx, chatID) {
			a.sendDenied(ctx, chatID, "user.need_invite")
			return true
		}
	case model.AccessWhitelist:
		if a.store != nil && !a.accessGranted(ctx, chatID) {
			a.sendDenied(ctx, chatID, "user.not_whitelisted")
			return true
		}
	}
	return false
}

// sendDenied — отказ во входе в закрытый бот. Меню человеку недоступно,
// поэтому кнопка поддержки (если она задана в контактах) — единственный
// способ найти, у кого просить доступ.
func (a *App) sendDenied(ctx context.Context, chatID int64, key string) {
	lang := a.lang(chatID)
	text := i18n.T(lang, key)
	sup := a.supportURL()
	if sup == "" {
		a.send(ctx, chatID, text)
		return
	}
	a.sendKB(ctx, chatID, text, [][]models.InlineKeyboardButton{
		{{Text: i18n.T(lang, "btn.support"), URL: sup}},
	})
}

func (a *App) showUsers(ctx context.Context, chatID int64, page int) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	if page < 0 {
		page = 0
	}
	users, total, err := a.store.ListUsers(ctx, usersPageSize, page*usersPageSize)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	if total == 0 {
		// Раздел «Торренты» доступен и на пустом списке: отчёты панели приходят
		// и по тем, кого бот ещё не видел.
		a.sendUsrKB(ctx, chatID, i18n.T(lang, "users.empty"),
			[][]models.InlineKeyboardButton{
				{btn(i18n.T(lang, "btn.torrents"), "torj:home")},
				homeRow(lang),
			})
		return
	}
	pages := (total + usersPageSize - 1) / usersPageSize

	mode := a.accessMode()
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.user_search"), "usr:find"), btn(i18n.T(lang, "btn.torrents"), "torj:home")},
		// Вайтлист — в «Доступе»: здесь кнопки дублировали его.
		{btn(i18n.T(lang, "access.btn_open", i18n.T(lang, "access.mode_"+mode)), "menu:access")},
	}
	now := time.Now().UTC()
	for _, u := range users {
		rows = append(rows, []models.InlineKeyboardButton{userListBtn(&u, a.userButtonLabel(ctx, &u), now)})
	}
	nav := paginationRow("usr:page:", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next"))
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows, homeRow(lang))

	a.sendKBSection(ctx, chatID, assets.SectionReferral, i18n.T(lang, "users.title", total, page+1, pages, i18n.T(lang, "users.legend")), rows)
}

// userListBtn — строка пользователя в списке: значок и цвет кнопки по статусу
// подписки. Срок берётся из зеркала в базе бота, без похода в панель; точный
// статус — в карточке.
func userListBtn(u *model.User, label string, now time.Time) models.InlineKeyboardButton {
	icon, style := userSubStatus(u, now)
	b := btn(icon+" "+label, "usr:view:"+strconv.FormatInt(u.TelegramID, 10))
	b.Style = style
	return b
}

func userSubStatus(u *model.User, now time.Time) (icon, style string) {
	if u.Blocked {
		return "🚫", ""
	}
	exp, err := time.Parse(time.RFC3339, u.SubExpireAt)
	switch {
	case u.SubExpireAt == "" || err != nil:
		return "⚪", ""
	case !exp.After(now):
		return "🔴", "danger"
	case u.NotifyKind == "trial":
		return "🔵", "primary"
	default:
		return "🟢", "success"
	}
}

func (a *App) reconcileWhitelist(ctx context.Context, chatID int64) {
	if a.store == nil {
		return
	}
	if ok, _ := a.store.IsWhitelistID(ctx, chatID); ok {
		_ = a.store.SetWhitelisted(ctx, chatID, true)
		_ = a.store.RemoveWhitelistID(ctx, chatID)
	}
}

// clearUserSearch забывает последнюю выдачу поиска.
func (a *App) clearUserSearch(chatID int64) {
	ui := a.getUI(chatID)
	ui.userQuery = ""
	ui.userPage = 0
}

// backToUserList — куда ведёт «Назад» из карточки пользователя.
func backToUserList(ui *uiState) string {
	if ui != nil && ui.userQuery != "" {
		return "usr:fpage:" + strconv.Itoa(ui.userPage)
	}
	return "usr:list"
}

// showUserSearch — выдача поиска по пользователям. Запрос берётся из состояния
// админа: в callback_data его не положить (лимит 64 байта, а ищут в том числе
// по кириллице).
func (a *App) showUserSearch(ctx context.Context, chatID int64, page int) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	ui := a.getUI(chatID)
	q := ui.userQuery
	if q == "" {
		a.showUsers(ctx, chatID, 0)
		return
	}
	if page < 0 {
		page = 0
	}
	users, total, err := a.store.SearchUsers(ctx, q, usersPageSize, page*usersPageSize)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	ui.userPage = page
	pages := (total + usersPageSize - 1) / usersPageSize

	var rows [][]models.InlineKeyboardButton
	now := time.Now().UTC()
	for _, u := range users {
		rows = append(rows, []models.InlineKeyboardButton{userListBtn(&u, a.userButtonLabel(ctx, &u), now)})
	}
	if nav := paginationRow("usr:fpage:", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
		rows = append(rows, nav)
	}

	// Запрос уходит в HTML-сообщение: без экранирования «R&D» или «<тест»
	// роняют отправку целиком, и экран просто не появляется.
	title := i18n.T(lang, "users.search_title", escapeName(q), total, page+1, max(pages, 1), i18n.T(lang, "users.legend"))
	if total == 0 {
		title = i18n.T(lang, "users.search_empty", escapeName(q))
		// В боте пусто — может, человек есть в панели, но не связан с чатом.
		if pu := a.searchPanelUser(ctx, q); pu != nil {
			name := escapeName(pu.Username)
			// Карточка есть только у тех, кто заходил в бота: кнопка на
			// несуществующую карточку молча вернула бы к списку.
			var inBot bool
			if pu.TelegramID != 0 {
				u, err := a.store.GetUser(ctx, pu.TelegramID)
				if err != nil {
					a.log.Warn("user search: карточка по учётке панели", "tg_id", pu.TelegramID, "err", err)
				}
				inBot = err == nil && u != nil
			}
			switch {
			case pu.Tag == remnawave.BotTagAdd:
				// Совет вписать Telegram ID доп-подписке сделал бы её «основной»
				// учёткой человека при поиске по Telegram ID.
				title += "\n\n" + i18n.T(lang, "users.panel_addsub", name)
			case pu.TelegramID == 0:
				title += "\n\n" + i18n.T(lang, "users.panel_free", name)
			case inBot:
				title += "\n\n" + i18n.T(lang, "users.search_panel", name, pu.TelegramID)
				rows = append(rows, []models.InlineKeyboardButton{
					btn("👤 "+pu.Username, "usr:view:"+strconv.FormatInt(pu.TelegramID, 10)),
				})
			default:
				title += "\n\n" + i18n.T(lang, "users.panel_new", name, pu.TelegramID)
				if a.accessMode() != model.AccessPublic && !a.accessGranted(ctx, pu.TelegramID) {
					title += "\n" + i18n.T(lang, "users.panel_closed")
				}
			}
		}
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.user_search"), "usr:find")})
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "menu:users")})
	a.sendUsrKB(ctx, chatID, title, rows)
}

// searchPanelUser — точное совпадение по имени учётки в панели: подстрочного
// поиска панель не умеет, но по нику она находит и тех, кого бот ещё не видел.
func (a *App) searchPanelUser(ctx context.Context, q string) *remnawave.PanelUser {
	panel := a.panelClient()
	if panel == nil {
		return nil
	}
	q = strings.TrimPrefix(strings.TrimSpace(q), "@")
	// Чистое число — это Telegram ID: по нику панель его не найдёт.
	if id, err := strconv.ParseInt(q, 10, 64); err == nil && id != 0 {
		u, err := panel.FindByTelegramID(ctx, id)
		if err != nil {
			return nil
		}
		return u
	}
	u, err := panel.FindByUsername(ctx, q)
	if err != nil {
		return nil
	}
	return u
}

// startUserSearch просит админа прислать запрос.
func (a *App) startUserSearch(ctx context.Context, chatID int64) {
	ui := a.getUI(chatID)
	ui.adminInput = "user_find"
	a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "users.search_ask"), "menu:users")
}

// applyUserSearch принимает поисковый запрос от админа.
func (a *App) applyUserSearch(ctx context.Context, chatID int64, text string) {
	ui := a.getUI(chatID)
	ui.adminInput = ""
	ui.userQuery = strings.TrimSpace(text)
	ui.userPage = 0
	// Чистый Telegram ID — открываем карточку сразу, без промежуточной выдачи.
	if id, err := strconv.ParseInt(ui.userQuery, 10, 64); err == nil && id != 0 && a.store != nil {
		if u, _ := a.store.GetUser(ctx, id); u != nil {
			a.showUser(ctx, chatID, id)
			return
		}
	}
	a.showUserSearch(ctx, chatID, 0)
}

// showWhitelist — кто на самом деле имеет доступ. Раньше этот экран показывал
// только предзаполненные ID, а они по устройству опустошаются при первом входе
// (см. reconcileWhitelist) — поэтому список выглядел пустым даже тогда, когда
// доступ был выдан всей базе.
func (a *App) showWhitelist(ctx context.Context, chatID int64, page int) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	if page < 0 {
		page = 0
	}
	users, total, err := a.store.ListWhitelistedUsers(ctx, usersPageSize, page*usersPageSize)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	ids := 0
	if list, err := a.store.ListWhitelistIDs(ctx); err == nil {
		ids = len(list)
	}
	pages := (total + usersPageSize - 1) / usersPageSize

	var rows [][]models.InlineKeyboardButton
	now := time.Now().UTC()
	for _, u := range users {
		rows = append(rows, []models.InlineKeyboardButton{userListBtn(&u, a.userButtonLabel(ctx, &u), now)})
	}
	if nav := paginationRow("usr:wlpage:", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
		rows = append(rows, nav)
	}
	// Подпись предзаполненных длинная: по кнопке в ряд, а не неровная пара.
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "btn.wl_add_id"), "usr:wladd")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "btn.wl_ids", ids), "usr:wlids")})
	if total > 0 {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.wl_clear"), "usr:wlclear")})
	}
	// Вайтлист открывается из «Доступа» — туда и назад.
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "menu:access")})

	title := i18n.T(lang, "wl.granted_title", total, page+1, max(pages, 1)) + "\n\n" + i18n.T(lang, "users.legend")
	if total == 0 {
		title = i18n.T(lang, "wl.granted_empty")
	}
	a.sendUsrKB(ctx, chatID, title, rows)
}

// showWhitelistIDs — предзаполненный список: Telegram ID тех, кто ещё не
// заходил в бота. При первом входе ID отсюда уезжает в доступ пользователя.
func (a *App) showWhitelistIDs(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	ids, err := a.store.ListWhitelistIDs(ctx)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.wl_add_id"), "usr:wladd")},
	}
	for _, id := range ids {
		sid := strconv.FormatInt(id, 10)
		rows = append(rows, []models.InlineKeyboardButton{
			btn("🗑 "+sid, "usr:wldel:"+sid),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "usr:wllist")})
	title := i18n.T(lang, "wl.list_title", len(ids))
	if len(ids) == 0 {
		title = i18n.T(lang, "wl.list_empty")
	}
	a.sendUsrKB(ctx, chatID, title, rows)
}

// clearWhitelistAll снимает доступ со всех разом. Обратная операция к выдаче
// доступа всей базе — без неё закрытый бот нечем закрыть на самом деле.
func (a *App) clearWhitelistAll(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	n, err := a.AdminWebWhitelistClear(ctx)
	switch {
	case err != nil && n > 0:
		setTelegramAuditStatus(ctx, telegramAuditPartial)
		a.noticeThen(ctx, chatID, i18n.T(lang, "wl.change_partial"), func() { a.showWhitelist(ctx, chatID, 0) })
	case err != nil:
		setTelegramAuditError(ctx, err)
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
	default:
		setTelegramAuditStatus(ctx, telegramAuditOK)
		a.log.Info("access: доступ снят со всех", "count", n)
		a.noticeThen(ctx, chatID, i18n.T(lang, "wl.cleared", n), func() { a.showWhitelist(ctx, chatID, 0) })
	}
}

func (a *App) reportWhitelistChange(ctx context.Context, chatID int64, err error, show func()) {
	lang := a.lang(chatID)
	if errors.Is(err, model.ErrWhitelistPartial) {
		setTelegramAuditStatus(ctx, telegramAuditPartial)
		a.noticeThen(ctx, chatID, i18n.T(lang, "wl.change_partial"), show)
		return
	}
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	show()
}

func (a *App) showUser(ctx context.Context, chatID, uid int64) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	u, err := a.store.GetUser(ctx, uid)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	if u == nil {
		a.showUsers(ctx, chatID, 0)
		return
	}
	created := u.CreatedAt
	if len(created) >= 10 {
		created = created[:10]
	}
	if created == "" {
		created = "—"
	}
	p2p := i18n.T(lang, "user.no")
	if u.P2PApproved {
		p2p = i18n.T(lang, "user.yes")
	}
	id := strconv.FormatInt(uid, 10)
	botBlocked := u.Blocked
	status := i18n.T(lang, "user.active")
	if botBlocked {
		status = i18n.T(lang, "user.blocked") + a.userBlockReasonLine(ctx, lang, u)
	}
	whitelisted := u.Whitelisted
	if !whitelisted && a.store != nil {
		if ok, _ := a.store.IsWhitelistID(ctx, uid); ok {
			whitelisted = true
		}
	}
	var wlBtn models.InlineKeyboardButton
	if whitelisted {
		wlBtn = btn(i18n.T(lang, "btn.whitelist_del"), "usr:wloff:"+id)
	} else {
		wlBtn = btn(i18n.T(lang, "btn.whitelist_add"), "usr:wlon:"+id)
	}
	var p2pBtn models.InlineKeyboardButton
	if u.P2PApproved {
		p2pBtn = btn(i18n.T(lang, "btn.p2p_deny"), "usr:p2poff:"+id)
	} else {
		p2pBtn = btn(i18n.T(lang, "btn.p2p_allow"), "usr:p2pon:"+id)
	}
	subBlock := i18n.T(lang, "user.no_sub")
	subExists, subBlocked := false, false
	panel := a.panelClient()
	if panel != nil {
		url, exp, st, ok, perr := panel.SubscriptionState(ctx, uid)
		if perr != nil {
			// «Панель не ответила» — не «подписки нет»: по второму админ
			// решил бы, что выдача не прошла, и выдал бы срок ещё раз.
			subBlock = i18n.T(lang, "user.sub_unknown")
		}
		if ok {
			subExists = true
			subBlocked = st == remnawave.StatusDisabled
			switch {
			case subBlocked:
				subBlock = i18n.T(lang, "user.sub_blocked", a.rewriteSub(url))
			case remnawave.IsEternal(exp):
				subBlock = i18n.T(lang, "user.sub_active_eternal", a.rewriteSub(url))
			default:
				subBlock = i18n.T(lang, "user.sub_active", formatExpire(exp, lang), a.rewriteSub(url))
			}
			if !subBlocked && strings.EqualFold(st, remnawave.StatusLimited) {
				subBlock += "\n" + i18n.T(lang, "user.sub_limited")
			}
		}
	}
	if line := a.userPlanLine(ctx, lang, u); line != "" {
		subBlock = line + "\n" + subBlock
	}
	if line := a.userBalanceLines(lang, u); line != "" {
		subBlock += "\n" + line
	}
	// Нарушения показываем только тем, у кого они есть: пустая строка «0»
	// в каждой карточке — это шум.
	torLine, torCount := "", 0
	if a.store != nil {
		// Считаем за всё время: гейт по 30 дням прятал бы кнопку у нарушителя
		// со старой историей, и открыть её было бы неоткуда.
		torCount, _ = a.store.CountTorrentReports(ctx, uid, "", "")
		if torCount > 0 {
			last30, _ := a.store.CountTorrentReports(ctx, uid, "",
				time.Now().UTC().Add(-torrentRepeatWindow).Format(time.RFC3339))
			torLine = "\n" + i18n.T(lang, "user.torrents", torCount, last30)
		}
	}

	var actions []models.InlineKeyboardButton
	if !botBlocked || (subExists && !subBlocked) {
		actions = append(actions, btn(i18n.T(lang, "btn.block"), "usr:block:"+id))
	}
	if botBlocked || (subExists && subBlocked) {
		actions = append(actions, btn(i18n.T(lang, "btn.unblock"), "usr:unblock:"+id))
	}
	grantRow := []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.user_grant"), "usr:gr:"+id)}
	if n := a.userPayCount(ctx, uid); n > 0 {
		grantRow = append(grantRow, btn(i18n.T(lang, "btn.user_pays", n), "usr:pays:"+id+":0"))
	}
	rows := [][]models.InlineKeyboardButton{grantRow, {p2pBtn, wlBtn}}
	if len(actions) > 0 {
		rows = append(rows, actions)
	}
	if torCount > 0 {
		rows = append(rows, []models.InlineKeyboardButton{
			btn(i18n.T(lang, "btn.torrent_user_log"), "torj:u:"+id),
		})
	}
	// Кнопка допусков к тарифам «по списку» показывается, только когда такие
	// тарифы есть: пустой экран из карточки — это шум.
	if a.hasListPlans(ctx) {
		rows = append(rows, []models.InlineKeyboardButton{
			btn(i18n.T(lang, "btn.user_plans"), "usr:plans:"+id),
		})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "btn.delete"), "usr:del:"+id)},
		[]models.InlineKeyboardButton{
			btn(i18n.T(lang, "btn.link_panel"), "usr:link:"+id),
			btn(i18n.T(lang, "btn.unlink_panel"), "usr:unlink:"+id),
		},
		// «Назад» из карточки возвращает в выдачу поиска, если админ пришёл
		// оттуда: иначе найденный человек стоил бы нового поиска.
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), backToUserList(a.getUI(chatID))), btn(i18n.T(lang, "btn.home"), "menu:home")},
	)
	a.sendUsrKB(ctx, chatID, i18n.T(lang, "user.card", a.userLabelFor(ctx, u), created, p2p, status, subBlock)+torLine, rows)
}

// clientPlanTitle — тариф текущей подписки для экранов клиента (чат,
// мини-апп, ЛК): на триале — «Пробный период», иначе тариф последней
// покупки под текущим именем. "" — тариф неизвестен (подписку выдали
// вручную или привязали учётку без покупки), строку тогда не показываем.
func (a *App) clientPlanTitle(ctx context.Context, lang string, uid int64) string {
	st := a.storeRef()
	if st == nil {
		return ""
	}
	u, err := st.GetUser(ctx, uid)
	if err != nil || u == nil {
		return ""
	}
	if u.NotifyKind == "trial" {
		return i18n.T(lang, "sub.plan_trial")
	}
	code := planCodeOf(u.Snapshot)
	if code == "" {
		return ""
	}
	p, err := a.planOrBase(ctx, code)
	if err != nil {
		p = nil
	}
	if p != nil {
		return planTitle(lang, p)
	}
	// Тариф удалён (или база не ответила) — имя, под которым его купили.
	return strings.TrimSpace(u.Snapshot.Name)
}

// planLine — строка тарифа на экране «Мои подписки».
func (a *App) planLine(ctx context.Context, lang string, uid int64) string {
	t := a.clientPlanTitle(ctx, lang, uid)
	if t == "" {
		return ""
	}
	return "\n\n" + i18n.T(lang, "sub.plan", html.EscapeString(t))
}

// userPlanLine — тариф последней покупки для карточки ("" — покупок не было).
// Имя берётся текущее: переименованный тариф показывается под новым именем.
func (a *App) userPlanLine(ctx context.Context, lang string, u *model.User) string {
	code := planCodeOf(u.Snapshot)
	if code == "" {
		return ""
	}
	p, err := a.planOrBase(ctx, code)
	if err != nil {
		p = nil
	}
	if p != nil {
		return i18n.T(lang, "user.plan", planTitleHTML(lang, p))
	}
	name := strings.TrimSpace(u.Snapshot.Name)
	if name == "" {
		name = code
	}
	if err != nil {
		return i18n.T(lang, "user.plan", html.EscapeString(name))
	}
	return i18n.T(lang, "user.plan_gone", html.EscapeString(name))
}

// userBalanceLines — баланс и реферальный заработок для карточки пользователя.
func (a *App) userBalanceLines(lang string, u *model.User) string {
	var lines []string
	if u.Balance != 0 || a.topUpOpen(false) || a.topUpOpen(true) {
		lines = append(lines, i18n.T(lang, "user.balance", kopecksToRub(u.Balance)))
	}
	if u.RefEarned > 0 {
		lines = append(lines, i18n.T(lang, "user.ref_earned", kopecksToRub(u.RefEarned)))
	}
	return strings.Join(lines, "\n")
}

func (a *App) userBlockState(ctx context.Context, uid int64) (botBlocked, subExists, subBlocked bool) {
	if a.store != nil {
		if u, _ := a.store.GetUser(ctx, uid); u != nil {
			botBlocked = u.Blocked
		}
	}
	panel := a.panelClient()
	if panel != nil {
		if _, _, st, ok := panel.SubscriptionFull(ctx, uid); ok {
			subExists = true
			subBlocked = st == remnawave.StatusDisabled
		}
	}
	return
}

func (a *App) onUsers(ctx context.Context, chatID int64, val string, srcMsgID int) {
	action, arg, _ := strings.Cut(val, ":")
	switch action {
	case "list":
		// Выход в обычный список закрывает поиск: иначе «Назад» из карточки,
		// открытой отсюда, увело бы в старую выдачу.
		a.clearUserSearch(chatID)
		a.showUsers(ctx, chatID, 0)
	case "page":
		page, _ := strconv.Atoi(arg)
		a.showUsers(ctx, chatID, page)
	case "view":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		a.showUser(ctx, chatID, uid)
	case "block":
		lang := a.lang(chatID)
		uid, _ := strconv.ParseInt(arg, 10, 64)
		botBlocked, subExists, subBlocked := a.userBlockState(ctx, uid)
		var rows [][]models.InlineKeyboardButton
		if !botBlocked && subExists && !subBlocked {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "block.btn_both"), "usr:blockboth:"+arg)})
		}
		if subExists && !subBlocked {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "block.btn_sub"), "usr:blocksub:"+arg)})
		}
		if !botBlocked {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "block.btn_bot"), "usr:blockbot:"+arg)})
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "usr:view:"+arg)})
		a.sendUsrKB(ctx, chatID, i18n.T(lang, "block.ask", arg), rows)
	case "unblock":
		lang := a.lang(chatID)
		uid, _ := strconv.ParseInt(arg, 10, 64)
		botBlocked, subExists, subBlocked := a.userBlockState(ctx, uid)
		var rows [][]models.InlineKeyboardButton
		if botBlocked && subExists && subBlocked {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "unblock.btn_both"), "usr:unblockboth:"+arg)})
		}
		if subExists && subBlocked {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "unblock.btn_sub"), "usr:unblocksub:"+arg)})
		}
		if botBlocked {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "unblock.btn_bot"), "usr:unblockbot:"+arg)})
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "usr:view:"+arg)})
		a.sendUsrKB(ctx, chatID, i18n.T(lang, "unblock.ask", arg), rows)
	case "blockboth", "blocksub", "blockbot":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		a.applyBlock(ctx, chatID, uid, action, srcMsgID)
	case "unblockboth", "unblocksub", "unblockbot":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		a.applyUnblock(ctx, chatID, uid, action, srcMsgID)
	case "wlon", "wloff":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		err := a.AdminWebSetWhitelist(ctx, uid, action == "wlon")
		a.reportWhitelistChange(ctx, chatID, err, func() { a.showUser(ctx, chatID, uid) })
	case "wlmode":
		// Старая кнопка «вайтлист вкл/выкл» из давних сообщений в чате: молча
		// менять режим по ней нельзя (можно случайно закрыть или открыть бота),
		// поэтому просто открываем экран доступа.
		a.showAccess(ctx, chatID)
	case "wladd":
		a.getUI(chatID).adminInput = "wl_add"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "wl.ask_ids"), "menu:access")
	case "find":
		a.startUserSearch(ctx, chatID)
	case "fpage":
		page, _ := strconv.Atoi(arg)
		a.showUserSearch(ctx, chatID, page)
	case "wllist":
		a.clearUserSearch(chatID)
		a.showWhitelist(ctx, chatID, 0)
	case "wlpage":
		page, _ := strconv.Atoi(arg)
		a.showWhitelist(ctx, chatID, page)
	case "wlids":
		a.showWhitelistIDs(ctx, chatID)
	case "wlclear":
		lang := a.lang(chatID)
		a.sendUsrKB(ctx, chatID, i18n.T(lang, "wl.clear_ask"), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "btn.wl_clear_ok"), "usr:wlclearok")},
			{btn(i18n.T(lang, "btn.back"), "usr:wllist")},
		})
	case "wlclearok":
		a.clearWhitelistAll(ctx, chatID)
	case "wldel":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		err := a.AdminWebWhitelistRemoveID(ctx, uid)
		a.reportWhitelistChange(ctx, chatID, err, func() { a.showWhitelistIDs(ctx, chatID) })
	case "p2pon", "p2poff":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		err := a.AdminWebSetP2PApproval(ctx, uid, action == "p2pon")
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "err.storage"))
			return
		}
		a.showUser(ctx, chatID, uid)
	case "plans":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		a.showUserPlanAccess(ctx, chatID, uid)
	case "gr":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		if uid == 0 {
			return
		}
		a.showGrantPlans(ctx, chatID, uid)
	case "grp":
		a.pickGrantPlan(ctx, chatID, arg)
	case "grt":
		a.pickGrantTerm(ctx, chatID, arg)
	case "grd":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		a.askGrantDays(ctx, chatID, uid)
	case "grok":
		a.confirmGrant(ctx, chatID, arg)
	case "grk":
		a.onGrantPack(ctx, chatID, arg)
	case "pays":
		uidStr, pageStr, _ := strings.Cut(arg, ":")
		uid, _ := strconv.ParseInt(uidStr, 10, 64)
		page, _ := strconv.Atoi(pageStr)
		if uid == 0 {
			return
		}
		a.showUserPayments(ctx, chatID, uid, page)
	case "pay":
		pidStr, pageStr, _ := strings.Cut(arg, ":")
		pid, _ := strconv.ParseInt(pidStr, 10, 64)
		page, _ := strconv.Atoi(pageStr)
		a.showUserPayment(ctx, chatID, pid, page, false)
	case "pg":
		uidStr, code, _ := strings.Cut(arg, ":")
		uid, _ := strconv.ParseInt(uidStr, 10, 64)
		a.toggleUserPlanAccess(ctx, chatID, uid, code)
	case "del":
		lang := a.lang(chatID)
		delUID, _ := strconv.ParseInt(arg, 10, 64)
		a.sendUsrKB(ctx, chatID, i18n.T(lang, "user.del_ask", a.userLabelByID(ctx, delUID)), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "btn.del_with_sub"), "usr:delfull:"+arg)},
			{btn(i18n.T(lang, "btn.del_bot_only"), "usr:delbot:"+arg)},
			{btn(i18n.T(lang, "btn.back"), "usr:view:"+arg)},
		})
	case "link":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		if uid == 0 {
			return
		}
		ui := a.getUI(chatID)
		ui.linkUID = uid
		ui.adminInput = "link_panel"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "user.link_ask", a.userLabelByID(ctx, uid)), "usr:view:"+arg)
	case "unlink":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		if uid == 0 {
			return
		}
		a.askUnlinkPanel(ctx, chatID, uid)
	case "unlinkok":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		if uid == 0 {
			return
		}
		a.adminUnlinkPanel(ctx, chatID, uid)
	case "delfull":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		a.adminDeleteUser(ctx, chatID, uid, true)
		a.showUsers(ctx, chatID, 0)
	case "delbot":
		uid, _ := strconv.ParseInt(arg, 10, 64)
		a.adminDeleteUser(ctx, chatID, uid, false)
		a.showUsers(ctx, chatID, 0)
	}
}

func (a *App) applyBlock(ctx context.Context, adminChat, uid int64, mode string, srcMsgID int) {
	a.applyAccess(ctx, adminChat, uid, mode, srcMsgID, true)
}

func (a *App) applyUnblock(ctx context.Context, adminChat, uid int64, mode string, srcMsgID int) {
	a.applyAccess(ctx, adminChat, uid, mode, srcMsgID, false)
}

// applyAccess — блокировка (block) и разблокировка одним ходом: в боте, в
// панели или там и там, смотря что выбрал администратор (mode). Доп-подписка
// идёт следом за основной: иначе после разблокировки она осталась бы
// выключенной навсегда и слияние подписок молча прекратилось бы.
func (a *App) applyAccess(ctx context.Context, adminChat, uid int64, mode string, srcMsgID int, block bool) {
	if uid == 0 || a.store == nil {
		return
	}
	prefix, done, fail := "unblock", "unblock.done", "unblock.fail"
	if block {
		prefix, done, fail = "block", "block.done", "block.fail"
	}
	alang := a.lang(adminChat)
	result, panelErr := a.setUserAccessCore(ctx, uid, mode, block)
	if panelErr != nil {
		a.notify(ctx, adminChat, "⚠️ "+panelErr.Error())
	}
	didBot, didSub := result.BotApplied, result.SubscriptionApplied
	switch effective := effMode(prefix, didBot, didSub); {
	case effective == mode && result.AddonError:
		setTelegramAuditStatus(ctx, telegramAuditPartial)
	case effective == mode:
		setTelegramAuditStatus(ctx, telegramAuditOK)
	case effective != "":
		setTelegramAuditStatus(ctx, telegramAuditPartial)
	default:
		setTelegramAuditStatus(ctx, telegramAuditFailed)
	}
	defer a.dropScreen(adminChat, []int{srcMsgID})
	if eff := effMode(prefix, didBot, didSub); eff != "" {
		if block {
			a.notifyBlockState(ctx, uid, eff)
		} else {
			a.notifyUnblockState(ctx, uid, eff)
		}
		a.send(ctx, adminChat, i18n.T(alang, done))
	} else {
		a.send(ctx, adminChat, i18n.T(alang, fail))
	}
	a.showUser(ctx, adminChat, uid)
}

// setUserAccessCore keeps the panel, add-on and local database in the same
// order for the Telegram and web adapters. They are not one transaction.
func (a *App) setUserAccessCore(ctx context.Context, uid int64, mode string, block bool) (model.AdminAccessResult, error) {
	prefix := "unblock"
	if block {
		prefix = "block"
	}
	wantBot := mode == prefix+"both" || mode == prefix+"bot"
	wantSub := mode == prefix+"both" || mode == prefix+"sub"
	var result model.AdminAccessResult
	var panelErr error
	if wantBot {
		if err := a.store.SetBlocked(ctx, uid, block); err == nil {
			result.BotApplied = true
		}
	}
	if wantSub {
		if panel := a.panelClient(); panel != nil {
			lk := a.panelUserLock(uid)
			lk.Lock()
			defer lk.Unlock()
			var found bool
			var err error
			if block {
				found, err = panel.DisableByTelegramID(ctx, uid)
			} else {
				found, err = panel.EnableByTelegramID(ctx, uid)
			}
			if err != nil {
				panelErr = err
				result.SubscriptionError = true
			} else {
				result.SubscriptionApplied = found
			}
			// Доп-подписка — вторая половина подписки: её сбой не прячется в
			// журнале, а делает исход частичным, и повтор доводит её следом.
			if err := a.setAddSubEnabledPanel(ctx, uid, !block); err != nil {
				result.AddonError = true
				panelErr = errors.Join(panelErr, err)
			}
		}
		a.invalidateSubCache(uid)
	}
	return result, panelErr
}

func effMode(prefix string, bot, sub bool) string {
	switch {
	case bot && sub:
		return prefix + "both"
	case sub:
		return prefix + "sub"
	case bot:
		return prefix + "bot"
	}
	return ""
}

func (a *App) notifyBlockState(ctx context.Context, uid int64, mode string) {
	if !hasChat(uid) {
		return
	}
	ulang := a.lang(uid)
	if mode == "blocksub" {
		a.notify(ctx, uid, i18n.T(ulang, "block.user_sub"))
		return
	}
	key := "block.user_bot"
	if mode == "blockboth" {
		key = "block.user_both"
	}
	a.msg.SendKB(ctx, uid, a.applyPremium(i18n.T(ulang, key)), nil)
}

func (a *App) notifyUnblockState(ctx context.Context, uid int64, mode string) {
	ulang := a.lang(uid)
	key := "unblock.user_bot"
	switch mode {
	case "unblockboth":
		key = "unblock.user_both"
	case "unblocksub":
		key = "unblock.user_sub"
	}
	a.notify(ctx, uid, i18n.T(ulang, key))
}

func (a *App) adminDeleteUser(ctx context.Context, adminChat, uid int64, deleteSub bool) {
	if a.store == nil {
		return
	}
	result, panelErr, userErr := a.deleteUserCore(ctx, uid, deleteSub)
	switch {
	case result.UserDeleted && result.PaymentsDeleted && result.RequestsDeleted && (!deleteSub || result.SubscriptionDeleted):
		setTelegramAuditStatus(ctx, telegramAuditOK)
	case result.UserDeleted || result.PaymentsDeleted || result.RequestsDeleted || result.SubscriptionDeleted || (deleteSub && result.AddonDeleted):
		setTelegramAuditStatus(ctx, telegramAuditPartial)
	default:
		setTelegramAuditStatus(ctx, telegramAuditFailed)
	}
	if panelErr != nil {
		a.notify(ctx, adminChat, "⚠️ "+panelErr.Error())
	}
	if userErr != nil {
		a.log.Error("удаление пользователя", "tg_id", uid, "err", userErr)
		a.notify(ctx, adminChat, "⚠️ "+userErr.Error())
	}
}

func (a *App) deleteUserCore(ctx context.Context, uid int64, deleteSub bool) (model.AdminDeleteUserResult, error, error) {
	a.p2pAdminMu.Lock()
	defer a.p2pAdminMu.Unlock()
	result := model.AdminDeleteUserResult{SubscriptionRequested: deleteSub}
	openRequest, _ := a.store.OpenP2PRequest(ctx, uid)
	var panelErr error
	panel := a.panelClient()
	if deleteSub && panel != nil {
		lk := a.panelUserLock(uid)
		lk.Lock()
		// B first: it is resolved through A's username, so deleting A first
		// would leave an orphan add-on user in the panel.
		panelErr = a.removeAddSub(ctx, uid)
		result.AddonDeleted = panelErr == nil
		if panelErr == nil {
			_, panelErr = panel.DeleteByTelegramID(ctx, uid)
			result.SubscriptionDeleted = panelErr == nil
		}
		lk.Unlock()
		a.invalidateSubCache(uid)
		if panelErr != nil {
			// Данные бота не трогаем: без пользователя повторить удаление
			// подписки было бы неоткуда, а живая подписка осталась бы без
			// хозяина в боте.
			return result, panelErr, nil
		}
	}
	a.invalidateSubCache(uid)
	result.PaymentsDeleted = a.store.DeletePaymentsByUser(ctx, uid) == nil
	result.RequestsDeleted = a.store.DeleteP2PRequestsByUser(ctx, uid) == nil
	if result.RequestsDeleted && openRequest != nil {
		a.removeP2PReceipt(openRequest.ID)
	}
	userErr := a.store.DeleteUser(ctx, uid)
	result.UserDeleted = userErr == nil
	// Поколение пропусков удалённого аккаунта перечитается из базы. Отметка о
	// заявке в кабинет тоже уходит: одобрение стёрто вместе с пользователем, и
	// при новом входе админу должна прийти новая заявка.
	a.forgetEpoch(uid)
	cabNotifyMu.Lock()
	delete(cabNotified, uid)
	cabNotifyMu.Unlock()
	return result, panelErr, userErr
}

func paymentTotals(ps []model.Payment) (users int, sums string) {
	seen := map[int64]struct{}{}
	byUnit := map[string]float64{}
	var order []string
	for _, p := range ps {
		seen[p.TelegramID] = struct{}{}
		fields := strings.Fields(p.Amount)
		if len(fields) == 0 {
			continue
		}
		v, err := strconv.ParseFloat(strings.Replace(fields[0], ",", ".", 1), 64)
		if err != nil {
			continue
		}
		unit := strings.TrimSpace(strings.Join(fields[1:], " "))
		if _, ok := byUnit[unit]; !ok {
			order = append(order, unit)
		}
		byUnit[unit] += v
	}
	users = len(seen)
	var parts []string
	for _, u := range order {
		num := strconv.FormatFloat(byUnit[u], 'f', -1, 64)
		if u != "" {
			num += " " + u
		}
		parts = append(parts, num)
	}
	return users, strings.Join(parts, " · ")
}

func (a *App) showPayments(ctx context.Context, chatID int64, page int) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	if page < 0 {
		page = 0
	}
	items, total, err := a.store.ListPayments(ctx, usersPageSize, page*usersPageSize)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	back := []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "menu:pay"), btn(i18n.T(lang, "btn.home"), "menu:home")}
	if total == 0 {
		a.sendPayKB(withAdminClosed(ctx), chatID, i18n.T(lang, "payments.empty"), [][]models.InlineKeyboardButton{back})
		return
	}
	pages := (total + usersPageSize - 1) / usersPageSize

	var sb strings.Builder
	sb.WriteString(i18n.T(lang, "payments.title", total, page+1, pages))
	if paid, err := a.store.PaidPayments(ctx); err == nil {
		users, _ := paymentTotals(paid)
		// Оплата с баланса в сумму не идёт: эти деньги уже посчитаны пополнением.
		money := make([]model.Payment, 0, len(paid))
		for _, p := range paid {
			if p.Method != model.PayMethodBalance {
				money = append(money, p)
			}
		}
		_, sums := paymentTotals(money)
		if sums == "" {
			sums = "—"
		}
		sb.WriteString("\n" + i18n.T(lang, "payments.totals", users, html.EscapeString(sums)))
	}
	sb.WriteString("\n\n" + i18n.T(lang, "upay.hint"))

	// Платёж — кнопка, как в платежах пользователя: таблица в моноширинном
	// блоке на телефоне не читалась, а подробности всё равно в карточке.
	var kbRows [][]models.InlineKeyboardButton
	plans := map[string]string{}
	who := map[int64][]string{}
	for i := range items {
		p := &items[i]
		kbRows = append(kbRows, []models.InlineKeyboardButton{
			btn(a.userPayLabel(ctx, lang, p, plans, a.payWho(ctx, p.TelegramID, who)...), "pay:card:"+strconv.FormatInt(p.ID, 10)+":"+strconv.Itoa(page)),
		})
	}
	if nav := paginationRow("pay:page:", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
		kbRows = append(kbRows, nav)
	}
	kbRows = append(kbRows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "paylog.btn_user"), "pay:user")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "paylog.btn"), "pay:log"), btn(i18n.T(lang, "paylog.btn_csv"), "pay:csv")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "paylog.btn_errors"), "pay:err")},
		back)
	// Сводка и кнопки — копировать нечего.
	a.sendPayKB(withAdminClosed(ctx), chatID, sb.String(), kbRows)
}

// truncRunes обрезает строку до n рун с «…»: имена тарифов в таблице платежей
// не должны раздувать колонку.
func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func padRight(s string, w int) string {
	cur := visualWidth(s)
	if cur >= w {
		return s
	}
	return s + strings.Repeat(" ", w-cur)
}

func visualWidth(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

func (a *App) onPayments(ctx context.Context, chatID int64, val string) {
	action, arg, _ := strings.Cut(val, ":")
	switch action {
	case "page":
		page, _ := strconv.Atoi(arg)
		a.showPayments(ctx, chatID, page)
	case "card":
		pidStr, pageStr, _ := strings.Cut(arg, ":")
		pid, _ := strconv.ParseInt(pidStr, 10, 64)
		page, _ := strconv.Atoi(pageStr)
		a.showUserPayment(ctx, chatID, pid, page, true)
	case "log":
		a.getUI(chatID).adminInput = "paylog"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "paylog.ask"), "menu:payments")
	case "csv":
		a.exportPayLogCSV(ctx, chatID)
	case "user":
		a.startPayUserSearch(ctx, chatID)
	case "err":
		a.showPayErrors(ctx, chatID, 7)
	case "errf":
		days, _ := strconv.Atoi(arg)
		a.exportPayErrors(ctx, chatID, days)
	case "notice":
		a.preparePaymentNotice(ctx, chatID, arg)
	case "noticeok", "noticeback":
		a.finishPaymentNotice(ctx, chatID, arg, action == "noticeok")
	}
}

func (a *App) showMySubs(ctx context.Context, chatID int64) {
	// Подписка, устройства и доп-подписка — про одного человека: в панели он
	// ищется один раз на показ экрана.
	ctx = remnawave.WithLookupMemo(ctx)
	lang := a.lang(chatID)
	panel := a.panelClient()
	home := []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.home"), "menu:home")}
	var snap remnawave.SubSnapshot
	ok := false
	var perr error
	if panel != nil {
		snap, ok, perr = panel.SubscriptionSnapshot(ctx, chatID)
		if ok {
			snap.URL = a.rewriteSub(snap.URL)
		}
	}
	url, expireAt, status := snap.URL, snap.ExpireAt, snap.Status
	if perr != nil {
		// Панель недоступна — это НЕ «подписки нет». Раньше платящему клиенту
		// во время аварии показывали «у вас нет активных подписок, нажмите
		// Купить», и он рисковал оплатить второй раз.
		a.log.Warn("экран подписки: панель недоступна", "err", perr, "user", chatID)
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "subs.unavailable"),
			[][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.mysubs"), "menu:mysubs")}, home})
		return
	}
	if !ok {
		rows := [][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.buy"), "menu:buy")}}
		// Автопродление можно было подключить и до того, как подписка кончилась:
		// выключить его должно быть можно и с этого экрана.
		if row := a.autoPayRow(ctx, chatID, lang); row != nil {
			rows = append(rows, row)
		}
		rows = append(rows, home)
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "subs.none"), rows)
		return
	}
	rows := [][]models.InlineKeyboardButton{}
	if sup := a.supportURL(); sup != "" {
		rows = append(rows, []models.InlineKeyboardButton{{Text: i18n.T(lang, "btn.support"), URL: sup}})
	}
	if status == remnawave.StatusDisabled {
		if row := a.autoPayRow(ctx, chatID, lang); row != nil {
			rows = append(rows, row)
		}
		rows = append(rows, home)
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "subs.blocked"), rows)
		return
	}
	// Истёкшая подписка и исчерпанный трафик раньше попадали в общую ветку
	// «активна»: человек видел «активна до <дата в прошлом>» и нерабочую
	// ссылку, а единственной кнопкой был сброс устройств — её и нажимали,
	// пытаясь починить, и теряли настроенные клиенты. Кнопки «Продлить» на
	// этом экране не было вообще ни при каком статусе.
	buyTraffic := a.buyTrafficRow(ctx, chatID)
	if key := subDeadKey(status, expireAt); key != "" {
		first := []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.renew"), "menu:renew")}
		text := i18n.T(lang, key, formatExpire(expireAt, lang))
		if buyTraffic != nil && key == "subs.limited" {
			first, text = buyTraffic, i18n.T(lang, "subs.limited_traffic")
		}
		rows = append(rows, first)
		if row := a.autoPayRow(ctx, chatID, lang); row != nil {
			rows = append(rows, row)
		}
		rows = append(rows, home)
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, text, rows)
		return
	}
	// Сам список устройств живёт на отдельном экране: здесь подпись под
	// баннером, а в неё длинный список не влезает.
	if buyTraffic != nil {
		rows = append([][]models.InlineKeyboardButton{buyTraffic}, rows...)
	}
	devLine, devList := a.devicesLine(ctx, chatID, panel)
	if devList {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "dev.btn_list"), "dev:list")})
	}
	if a.geoShown(ctx) {
		rows = append(rows, []models.InlineKeyboardButton{a.geoButton(lang)})
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "dev.btn_reset"), "dev:reset")})
	if row := a.autoPayRow(ctx, chatID, lang); row != nil {
		rows = append(rows, row)
	}
	rows = append(rows, home)
	tl := trafficLine(lang, snap)
	if remnawave.IsEternal(expireAt) && snap.TrafficLimit > 0 && tl != "" && a.onTrafficPlan(ctx, chatID) {
		if r := i18n.T(lang, "sub.traffic_noreset"); r != "" {
			tl += "\n" + r
		}
	}
	text := a.subActiveText(ctx, chatID, url, expireAt) + a.planLine(ctx, lang, chatID) + tl + devLine + a.addSubLine(ctx, chatID)
	a.sendKBSection(ctx, chatID, assets.SectionMySubscription, text, rows)
}

// addSubLine renders the add-on subscription's state ("доп-сервер") under the
// devices line. Without it the only signal a user gets when the add-on traffic
// runs out is a stub entry inside the config. Returns "" when the feature is
// off, the user has no add-on, or the panel can't be read — the screen then
// looks exactly as before.
func (a *App) addSubLine(ctx context.Context, chatID int64) string {
	info, ok := a.addSubStatus(ctx, chatID)
	if !ok {
		return ""
	}
	lang := a.lang(chatID)
	// Название опции — тарифа пользователя (или общее): у каждого тарифа опция
	// может называться по-своему.
	name := html.EscapeString(a.userAddSubName(ctx, chatID))
	switch {
	case strings.EqualFold(info.Status, remnawave.StatusDisabled):
		return "\n" + i18n.T(lang, "sub.addsub_off", name)
	case info.Exhausted:
		return "\n" + i18n.T(lang, "sub.addsub_out", name)
	case info.Limit <= 0:
		return "\n" + i18n.T(lang, "sub.addsub_unlim", name)
	}
	left := info.Limit - info.Used
	if left < 0 {
		left = 0
	}
	return "\n" + i18n.T(lang, "sub.addsub", name, formatGB(left), formatGB(info.Limit))
}

// formatGB renders a byte count as GB with one decimal (trailing ".0" dropped).
func formatGB(b int64) string {
	if b <= 0 {
		return "0"
	}
	gb := float64(b) / (1024 * 1024 * 1024)
	s := strconv.FormatFloat(gb, 'f', 1, 64)
	return strings.TrimSuffix(s, ".0")
}

// trafficLine — трафик периода и дата следующего сброса на экране подписки.
func trafficLine(lang string, s remnawave.SubSnapshot) string {
	var line string
	if s.TrafficLimit > 0 {
		line = i18n.T(lang, "sub.traffic", formatGB(s.TrafficUsed), formatGB(s.TrafficLimit))
	} else {
		line = i18n.T(lang, "sub.traffic_unlim", formatGB(s.TrafficUsed))
	}
	if !s.NextReset.IsZero() {
		if r := i18n.T(lang, "sub.traffic_reset", s.NextReset.In(displayTZ).Format("02.01.2006")); r != "" {
			line += "\n" + r
		}
	}
	if line == "" {
		return ""
	}
	return "\n\n" + line
}

// devicesLine renders a read-only "connected[/allowed]" devices line for the
// "My subscription" screen. When the user has no explicit device limit
// (unlimited / limit disabled) it shows ONLY the connected count. Returns ""
// when the panel is unavailable or HWID data cannot be fetched, so the screen
// degrades gracefully. View-only: it never registers or removes devices.
//
// Второе значение — есть ли что показать на экране «Устройства»: по нему
// экран подписки решает, рисовать ли кнопку. Считается из того же ответа
// панели, что и счётчик, — второй запрос ради кнопки не нужен.
func (a *App) devicesLine(ctx context.Context, chatID int64, panel *remnawave.Client) (line string, hasList bool) {
	if panel == nil {
		return "", false
	}
	info, ok := panel.DevicesByTelegramID(ctx, chatID)
	if !ok {
		return "", false
	}
	info = a.withHwidDefault(ctx, info)
	lang := a.lang(chatID)
	val := strconv.Itoa(info.Used)
	if info.HasLimit {
		val += " / " + strconv.Itoa(info.Limit)
	}
	line = "\n\n" + i18n.T(lang, "sub.devices", val)
	if !a.devicesConfig().Show() || len(info.List) == 0 {
		return line, false
	}
	return line + "\n" + i18n.T(lang, "sub.devices_hint"), true
}

// subDeadKey — подписка не работает: какой текст показать. Пустая строка —
// подписка живая.
//
// Статус проверяется первым, но и дата не лишняя: панель могла ещё не
// пересчитать статус, а срок уже в прошлом.
func subDeadKey(status, expireAt string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case remnawave.StatusExpired:
		return "subs.expired"
	case remnawave.StatusLimited:
		return "subs.limited"
	}
	if t, err := time.Parse(time.RFC3339, expireAt); err == nil && !t.After(time.Now()) {
		return "subs.expired"
	}
	return ""
}

// askUnlinkPanel показывает, какая учётка отвяжется, и просит подтвердить.
func (a *App) askUnlinkPanel(ctx context.Context, chatID, uid int64) {
	lang := a.lang(chatID)
	id := strconv.FormatInt(uid, 10)
	panel := a.panelClient()
	if panel == nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "user.unlink_fail", i18n.T(lang, "squads.no_panel")))
		return
	}
	pu, reason, err := a.adminUnlinkTarget(ctx, panel, uid)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "user.unlink_fail", html.EscapeString(err.Error())))
		return
	}
	if reason != "" {
		a.sendUsrKB(ctx, chatID, i18n.T(lang, reason), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "btn.back"), "usr:view:"+id)},
		})
		return
	}
	ui := a.getUI(chatID)
	ui.unlinkUID, ui.unlinkRef = uid, pu.Ref.Key()
	a.sendUsrKB(ctx, chatID, i18n.T(lang, "user.unlink_ask", escapeName(pu.Username), a.userLabelByID(ctx, uid)), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.unlink_confirm"), "usr:unlinkok:"+id)},
		{btn(i18n.T(lang, "btn.back"), "usr:view:"+id)},
	})
}
