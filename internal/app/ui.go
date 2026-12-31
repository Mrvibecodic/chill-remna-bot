package app

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

//go:embed banner_default.jpg
var defaultBanner []byte

var botEmojis = []struct{ E, Use string }{
	{"👋", "приветствие на /start"},
	{"✅", "подтверждение: «Я оплатил», активация подписки, доступ"},
	{"❌", "отказ оплаты, ошибка, кнопка «Закрыть»"},
	{"⏳", "«запускаю обновление…» и другие процессы"},
	{"🕒", "«скриншот получен, ожидайте подтверждения»"},
	{"🔒", "P2P: нужно одобрение администратора"},
	{"📸", "просьба прислать скриншот оплаты"},
	{"💳", "кнопка «Купить», карта в P2P, методы оплаты"},
	{"📦", "выбор тарифа, «моя подписка»"},
	{"📭", "пусто: «нет активных подписок», «тарифы не настроены»"},
	{"🙏", "«способы оплаты пока не настроены»"},
	{"🔥", "подсказка «чаще всего выбирают X мес»"},
	{"⭐", "оплата через Telegram Stars"},
	{"🎁", "триал, кнопка «🎁 Триал», уведомление об активации"},
	{"🏠", "кнопка «На главную»"},
	{"📲", "кнопка «Мои подписки»"},
	{"👥", "кнопка «Группа» на главной у юзера"},
	{"🛟", "кнопка «Поддержка» на главной у юзера"},
	{"📜", "документы сервиса: соглашение и политика конфиденциальности"},
	{"🚪", "кнопка «Не сейчас» на экране согласия"},
}

func (a *App) botLang() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg != nil && a.botCfg.Language != "" {
		return a.botCfg.Language
	}
	return i18n.Fallback
}

func displayName(lang, first, username string) string {
	if first != "" {
		return escapeName(first)
	}
	if username != "" {
		return "@" + escapeName(username)
	}
	return i18n.T(lang, "menu.friend")
}

func userLabel(u *model.User) string { return userLabelWith(u, escapeName) }

// userLabelWith — подпись с нужной обработкой имени: для текста сообщения
// экранирование, для подписи кнопки — как есть (Telegram показал бы &amp;).
func userLabelWith(u *model.User, name func(string) string) string {
	id := strconv.FormatInt(u.TelegramID, 10)
	nick := ""
	switch {
	case u.Username != "":
		nick = "@" + name(u.Username)
	case u.FirstName != "":
		nick = name(u.FirstName)
	}
	if nick == "" {
		return id
	}
	return nick + " (" + id + ")"
}

func (a *App) userLabelByID(ctx context.Context, id int64) string {
	if a.store != nil {
		// Карточка читается ОДИН раз: подпись рисуется в списках пользователей
		// построчно, и второе чтение на строку удваивало бы запросы к базе.
		if u, _ := a.store.GetUser(ctx, id); u != nil {
			return a.userLabelFor(ctx, u)
		}
		if l := a.emailLabel(ctx, id); l != "" {
			return l
		}
	}
	return strconv.FormatInt(id, 10)
}

// userLabelFor — подпись пользователя в текстах админки (карточки,
// уведомления): «почта / @ник (ID)», если у аккаунта оба способа входа, иначе
// тот, что есть. Почта бывает только у аккаунтов, заведённых в кабинете; после
// привязки Telegram такой аккаунт положительный, и у него оба способа.
func (a *App) userLabelFor(ctx context.Context, u *model.User) string {
	email := a.emailLabel(ctx, u.TelegramID)
	switch {
	case email != "" && u.TelegramID > 0:
		return email + " / " + userLabel(u)
	case email != "":
		return email
	}
	return userLabel(u)
}

func (a *App) emailLabel(ctx context.Context, id int64) string {
	return a.emailLabelWith(ctx, id, escapeName)
}

func (a *App) emailLabelWith(ctx context.Context, id int64, name func(string) string) string {
	if a.store == nil {
		return ""
	}
	if wu, _ := a.store.GetWebUserByTgID(ctx, id); wu != nil && wu.Email != "" {
		// Эскейп обязателен: e-mail — свободный ввод при регистрации в
		// кабинете и попадает в сообщения с ParseModeHTML.
		return name(wu.Email)
	}
	return ""
}

// userButtonLabel — подпись пользователя на кнопке списка, без
// HTML-экранирования. Подпись — по способу регистрации (почта или @ник), а
// второй способ входа показывает только значок: 💬 после почты — к аккаунту
// привязан Telegram. Один способ — без значков.
func (a *App) userButtonLabel(ctx context.Context, u *model.User) string {
	if email := a.emailLabelWith(ctx, u.TelegramID, plainName); email != "" {
		if u.TelegramID > 0 {
			return email + " " + tgLinkedMark
		}
		return email
	}
	return userLabelWith(u, plainName)
}

// tgLinkedMark — значок «к почтовому аккаунту привязан Telegram».
const tgLinkedMark = "💬"

// plainName — имя для подписи кнопки: та же обрезка, что у escapeName, без
// экранирования.
func plainName(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > nameMaxLen {
		s = string(r[:nameMaxLen]) + "…"
	}
	return s
}

const subCacheTTL = 30

func (a *App) userHasSub(ctx context.Context, chatID int64) bool {

	a.subMu.Lock()
	if a.subCache != nil {
		if e, ok := a.subCache[chatID]; ok && time.Now().Before(e.expireAt) {
			a.subMu.Unlock()
			return e.has
		}
	}
	a.subMu.Unlock()

	panel := a.panelClient()
	if panel == nil {
		return false
	}
	_, _, _, has, err := panel.SubscriptionState(ctx, chatID)
	if err != nil {
		// Панель молчит — это НЕ «подписки нет». Отрицательный ответ при
		// аварии кэшировался на полминуты и переживал возвращение панели:
		// платящий клиент полминуты видел «у вас нет подписок, купите».
		// Отдаём последнее известное значение и ничего не запоминаем.
		a.subMu.Lock()
		last := false
		if a.subCache != nil {
			if e, ok := a.subCache[chatID]; ok {
				last = e.has
			}
		}
		a.subMu.Unlock()
		return last
	}

	a.subMu.Lock()
	if a.subCache == nil {
		a.subCache = map[int64]subCacheEntry{}
	}
	a.subCache[chatID] = subCacheEntry{has: has, expireAt: time.Now().Add(subCacheTTL * time.Second)}
	a.subMu.Unlock()
	return has
}

func (a *App) invalidateSubCache(chatID int64) {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	if a.subCache != nil {
		delete(a.subCache, chatID)
	}
}

func (a *App) navRow(ctx context.Context, chatID int64) []models.InlineKeyboardButton {
	lang := a.lang(chatID)
	var row []models.InlineKeyboardButton
	if a.userHasSub(ctx, chatID) {
		row = append(row, btn(i18n.T(lang, "btn.mysubs"), "menu:mysubs"))
		if a.renewEligible(ctx, chatID) {
			row = append(row, btn(i18n.T(lang, "btn.renew"), "menu:renew"))
		}
		// Витрина: продлить свой тариф или сменить его можно в любой день.
		row = append(row, btn(i18n.T(lang, "btn.tariffs"), "menu:buy"))
	} else {
		if a.trialAvailable(ctx, chatID) {
			row = append(row, btn(i18n.T(lang, "btn.trial_user"), "menu:trial"))
		}
		row = append(row, btn(i18n.T(lang, "btn.buy"), "menu:buy"))
	}
	if a.walletInMenu(ctx, chatID) {
		row = append(row, btn(i18n.T(lang, "btn.balance"), "menu:balance"))
	}
	return row
}

// walletInMenu — кошелёк в главном меню: пока его можно пополнить в Telegram
// или на нём есть деньги (рефералка, промокод на баланс). Пустой кошелёк без
// пополнения в меню не нужен — промокод вводится и в витрине.
func (a *App) walletInMenu(ctx context.Context, chatID int64) bool {
	return a.topUpOpen(false) || a.userBalance(ctx, chatID) > 0
}

// renewEligible — кнопка «Продлить»: у подписки есть тариф бота, до конца 7
// дней и меньше. Триал не продлевают — с него переходят на тариф через
// витрину; у трафик-тарифа срока нет. Одно правило для чата, мини-аппа и
// кабинета.
func (a *App) renewEligible(ctx context.Context, chatID int64) bool {
	if a.store == nil {
		return false
	}
	u, _ := a.store.GetUser(ctx, chatID)
	if u == nil || u.NotifyKind == "trial" || planCodeOf(u.Snapshot) == "" || u.Snapshot.IsTraffic() {
		return false
	}
	if u.SubExpireAt == "" {
		return false
	}
	exp, err := time.Parse(time.RFC3339, u.SubExpireAt)
	if err != nil {
		return false
	}
	return daysUntil(exp, time.Now().UTC()) <= 7
}

func (a *App) contactRows() [][]models.InlineKeyboardButton {
	a.mu.Lock()
	g, sup := "", ""
	if a.botCfg != nil {
		g, sup = a.botCfg.Contact.GroupURL, a.botCfg.Contact.SupportURL
	}
	lang := i18n.Fallback
	if a.botCfg != nil && a.botCfg.Language != "" {
		lang = a.botCfg.Language
	}
	a.mu.Unlock()
	// Второй рубеж: адрес из конфига мог попасть туда до проверки при вводе
	// (старая установка) или из импорта. Битая кнопка отвергает всё сообщение
	// целиком, поэтому лучше показать меню без неё, чем не показать вовсе.
	var row []models.InlineKeyboardButton
	if validButtonURL(g) {
		row = append(row, models.InlineKeyboardButton{Text: i18n.T(lang, "btn.group"), URL: g})
	}
	if validButtonURL(sup) {
		row = append(row, models.InlineKeyboardButton{Text: i18n.T(lang, "btn.support"), URL: sup})
	}
	if len(row) == 0 {
		return nil
	}
	return [][]models.InlineKeyboardButton{row}
}

// sendPayKB renders a Sales sub-screen on the parent "Продажи" banner so that
// navigation within the category edits the caption in place (no delete+resend).
func (a *App) sendPayKB(ctx context.Context, chatID int64, text string, rows [][]models.InlineKeyboardButton) {
	a.sendKBSection(ctx, chatID, assets.SectionBuySubscription, text, rows)
}

func (a *App) sendSysKB(ctx context.Context, chatID int64, text string, rows [][]models.InlineKeyboardButton) {
	a.sendKBSection(ctx, chatID, assets.SectionAdminStats, text, rows)
}

func (a *App) sendIfaceKB(ctx context.Context, chatID int64, text string, rows [][]models.InlineKeyboardButton) {
	a.sendKBSection(ctx, chatID, assets.SectionAdminIface, text, rows)
}

func (a *App) sendMktKB(ctx context.Context, chatID int64, text string, rows [][]models.InlineKeyboardButton) {
	a.sendKBSection(ctx, chatID, assets.SectionPromoCode, text, rows)
}

// sendUsrKB renders an admin Users screen on the shared Users/referral banner
// so navigation within the section edits the caption in place.
func (a *App) sendUsrKB(ctx context.Context, chatID int64, text string, rows [][]models.InlineKeyboardButton) {
	a.sendKBSection(ctx, chatID, assets.SectionReferral, text, rows)
}

func homeRow(lang string) []models.InlineKeyboardButton {
	return []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.home"), "menu:home")}
}

// toggleBtn renders an on/off button whose label reflects the current state,
// so the admin sees the state without reading the title.
func toggleBtn(lang string, on bool, cb string) models.InlineKeyboardButton {
	key := "btn.toggle_off"
	if on {
		key = "btn.toggle_on"
	}
	return btn(i18n.T(lang, key), cb)
}

func navBack(lang, backCB string) []models.InlineKeyboardButton {
	return []models.InlineKeyboardButton{
		btn(i18n.T(lang, "btn.back"), backCB),
		btn(i18n.T(lang, "btn.home"), "menu:home"),
	}
}

// paginationRow builds a prev/next navigation row. prefix is the callback prefix
// up to and including the trailing separator (e.g. "usr:page:"); the target page
// index is appended. Returns nil when there is only a single page.
func paginationRow(prefix string, page, pages int, prevLabel, nextLabel string) []models.InlineKeyboardButton {
	var nav []models.InlineKeyboardButton
	if page > 0 {
		nav = append(nav, btn(prevLabel, prefix+strconv.Itoa(page-1)))
	}
	if page+1 < pages {
		nav = append(nav, btn(nextLabel, prefix+strconv.Itoa(page+1)))
	}
	return nav
}

func (a *App) adminMenuRows(lang string) [][]models.InlineKeyboardButton {
	return [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "menu.cat_pay"), "menu:pay"), btn(i18n.T(lang, "menu.cat_marketing"), "menu:marketing")},
		{btn(i18n.T(lang, "menu.cat_iface"), "menu:iface"), btn(i18n.T(lang, "btn.users"), "menu:users")},
		{btn(i18n.T(lang, "menu.cat_system"), "menu:system"), btn(i18n.T(lang, "btn.preview"), "menu:preview")},
	}
}

func (a *App) showIface(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.sendKBSection(ctx, chatID, assets.SectionAdminIface, i18n.T(lang, "menu.iface_title"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.banner"), "menu:welcome"), btn(i18n.T(lang, "btn.emoji"), "menu:emoji")},
		{btn(i18n.T(lang, "btn.section_banners"), "menu:welcome_sections")},
		{btn(i18n.T(lang, "btn.texts"), "tx:home"), btn(i18n.T(lang, "btn.devices_admin"), "menu:devices")},
		{btn(i18n.T(lang, "btn.pay_names"), "tx:pm")},
		{btn(i18n.T(lang, "btn.contacts"), "menu:contacts")},
		{btn(i18n.T(lang, "btn.geo_admin"), "menu:geo")},
		{btn(i18n.T(lang, "btn.menu_buttons"), cbMenuButtons+":open")},
		{btn(i18n.T(lang, "btn.webui"), "menu:webui")},
		{btn(i18n.T(lang, "btn.bot_lang")+": "+i18n.T(lang, "lang.name_"+lang), "menu:botlang")},
		homeRow(lang),
	})
}

// showBotLang — выбор языка бота.
//
// До этого язык задавался только на первом шаге первичного мастера, и сменить
// его после установки было нельзя вообще ничем: переустановка стартует сразу с
// выбора базы, а обработчик языка живёт только при активном мастере.
func (a *App) showBotLang(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.sendKBSection(ctx, chatID, assets.SectionAdminIface, i18n.T(lang, "lang.title"), [][]models.InlineKeyboardButton{
		{btn("🇷🇺 "+i18n.T(lang, "lang.name_ru"), "botlang:ru"), btn("🇬🇧 "+i18n.T(lang, "lang.name_en"), "botlang:en")},
		{btn(i18n.T(lang, "btn.back"), "menu:iface"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

// setBotLang меняет язык бота и сразу перерисовывает экран уже на новом.
func (a *App) setBotLang(ctx context.Context, chatID int64, code string) {
	if err := a.setBotLangCore(ctx, code); err != nil {
		a.sendHome(ctx, chatID, "Не удалось сохранить язык бота.")
		return
	}
	a.showBotLang(ctx, chatID)
}

// showPay — «Продажи»: история и аналитика, вход в тарифы и в способы оплаты.
// Настройки разнесены по двум подменю: одним полотном из двадцати кнопок на
// телефоне не пользоваться.
func (a *App) showPay(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	var on []string
	for _, m := range a.payMethodsMenu() {
		if m.on {
			on = append(on, i18n.T(lang, m.short))
		}
	}
	methods := i18n.T(lang, "sales.methods_none")
	if len(on) > 0 {
		methods = strings.Join(on, ", ")
	}
	plans := 0
	if list, err := a.plansOnSale(ctx); err == nil {
		plans = len(list)
	}
	a.sendKBSection(withAdminClosed(ctx), chatID, assets.SectionBuySubscription, i18n.T(lang, "sales.title", methods, plans), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.payments"), "menu:payments"), btn(i18n.T(lang, "btn.analytics"), "menu:analytics")},
		{btn(i18n.T(lang, "btn.sales_plans"), "menu:payplans")},
		{btn(i18n.T(lang, "btn.sales_methods"), "menu:paymethods")},
		homeRow(lang),
	})
}

// showPayPlans — «Продажи → Тарифы и триал»: лимиты тарифов, сквады,
// доп-подписка.
func (a *App) showPayPlans(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.mu.Lock()
	strat := "MONTH"
	addsubOn, addsubGB, addsubInt := false, 0, 0
	if a.botCfg != nil {
		strat = a.botCfg.Pricing.ResetStrategy()
		addsubOn = a.botCfg.AddSub.Enabled
		addsubGB = a.botCfg.AddSub.TrafficGB
		addsubInt = len(a.botCfg.AddSub.InternalSquads)
	}
	a.mu.Unlock()
	internalCSV, externalName := a.squadDisplay(ctx)
	title := i18n.T(lang, "sales.plans_title",
		a.formatTrafficLimits(), a.formatDeviceLimits(ctx, lang), resetName(lang, strat), internalCSV, externalName)
	if addsubOn {
		traffic := i18n.T(lang, "addsub.unlimited")
		if addsubGB > 0 {
			traffic = strconv.Itoa(addsubGB) + " GB"
		}
		title += i18n.T(lang, "subsetup.addsub_block", traffic, addsubInt)
	}
	title += a.planUsersBlock(ctx, lang)
	// Лимиты и сквады — сводка, копировать из неё нечего.
	a.sendKBSection(withAdminClosed(ctx), chatID, assets.SectionBuySubscription, title, [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.plans"), "menu:plans")},
		{btn(i18n.T(lang, "subsetup.btn_quick"), "prc:quick")},
		{btn(i18n.T(lang, "subsetup.btn_manual"), "menu:pricing")},
		{btn(i18n.T(lang, "btn.trial_admin"), "menu:trial"), btn(i18n.T(lang, "btn.squads"), "menu:squads")},
		{btn(i18n.T(lang, "btn.addsub"), "menu:addsub"), btn(i18n.T(lang, "btn.grace_admin"), "menu:grace")},
		navBack(lang, "menu:pay"),
	})
}

// planUsersBlock — сколько людей с действующей подпиской на каждом тарифе, по
// базе бота.
func (a *App) planUsersBlock(ctx context.Context, lang string) string {
	st := a.storeRef()
	if st == nil {
		return ""
	}
	users, err := st.PlanAudience(ctx)
	if err != nil {
		return ""
	}
	plans, err := st.ListPlans(ctx)
	if err != nil {
		return ""
	}
	byPlan := map[string]int{}
	trial := 0
	for i := range users {
		switch {
		case !panelSubAlive(users[i].SubExpireAt):
		case users[i].NotifyKind == "trial":
			trial++
		default:
			byPlan[planCodeOf(users[i].Snapshot)]++
		}
	}
	var lines strings.Builder
	total := trial
	for i := range plans {
		n := byPlan[plans[i].Code]
		delete(byPlan, plans[i].Code)
		total += n
		lines.WriteString(i18n.T(lang, "sales.plan_users_line", planTitleHTML(lang, &plans[i]), n))
	}
	other := 0
	for _, n := range byPlan {
		other += n
	}
	total += other
	out := i18n.T(lang, "sales.plan_users", total, lines.String(), trial, other)
	// Грейс — не подписка: оплаченный срок кончился, считаем отдельно.
	if n, err := st.CountActiveGraces(ctx); err == nil && (n > 0 || a.graceCfg().Enabled) {
		out += i18n.T(lang, "sales.plan_users_grace", n)
	}
	return out
}

// payMethodItem — способ оплаты в меню «Способы оплаты».
type payMethodItem struct {
	short, cb string
	on        bool
}

// payMethodsMenu — способы оплаты по порядку, с включённостью.
func (a *App) payMethodsMenu() []payMethodItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.botCfg
	if c == nil {
		c = &model.BotConfig{}
	}
	return []payMethodItem{
		{"paym.p2p", "menu:p2p", c.P2P.Enabled},
		{"paym.stars", "menu:stars", c.Stars.Enabled},
		{"paym.yookassa", "menu:yookassa", c.YooKassa.Enabled},
		{"paym.cryptobot", "menu:cryptobot", c.CryptoBot.Enabled},
		{"paym.platega", "menu:platega", c.Platega.Enabled},
		{"paym.heleket", "menu:heleket", c.Heleket.Enabled},
		{"paym.tribute", "menu:tribute", c.Tribute.Enabled},
		{"paym.yoomoney", "menu:yoomoney", c.YooMoney.Enabled},
	}
}

// showPayMethods — «Продажи → Способы оплаты»: включён способ или нет, видно
// на кнопке.
func (a *App) showPayMethods(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	var rows [][]models.InlineKeyboardButton
	var row []models.InlineKeyboardButton
	for _, m := range a.payMethodsMenu() {
		mark := "❌ "
		if m.on {
			mark = "✅ "
		}
		row = append(row, btn(mark+i18n.T(lang, m.short), m.cb))
		if len(row) == 2 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "btn.pay_access"), "pacc:home")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "btn.wallet"), "menu:wallet"), btn(i18n.T(lang, "btn.moynalog"), "menu:moynalog")},
		navBack(lang, "menu:pay"),
	)
	// Открыт, как и экраны способов (там карты и ключи): между открытыми и
	// закрытыми экранами Telegram не даёт править сообщение на месте.
	a.sendKBSection(ctx, chatID, assets.SectionBuySubscription, i18n.T(lang, "sales.methods_title"), rows)
}

func (a *App) showMarketing(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.sendKBSection(ctx, chatID, assets.SectionPromoCode, i18n.T(lang, "menu.marketing_title"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.promo_admin"), "menu:promoadmin"), btn(i18n.T(lang, "btn.referral_admin"), "menu:refadmin")},
		{btn(i18n.T(lang, "btn.broadcast"), "menu:broadcast"), btn(i18n.T(lang, "btn.notify"), "menu:notify")},
		homeRow(lang),
	})
}

// showSystem — «Система». Обновление вынесено в подменю: «Обновить» там
// запускается сразу, без подтверждения, и первой кнопкой раздела ему не место.
func (a *App) showSystem(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	// Открыт, как и большинство его экранов (адреса, ключи, журнал): между
	// открытыми и закрытыми экранами сообщение не правится на месте.
	a.sendKBSection(ctx, chatID, assets.SectionAdminStats, i18n.T(lang, "menu.system_title"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.status"), "menu:status"), btn(i18n.T(lang, "btn.apilog"), "menu:apilog")},
		{btn(i18n.T(lang, "btn.updates"), "menu:updates"), btn(i18n.T(lang, "btn.backup"), "menu:backup")},
		{btn(i18n.T(lang, "btn.panelauth"), "menu:panelauth")},
		{btn(i18n.T(lang, "btn.webhooks"), "menu:webhooks"), btn(i18n.T(lang, "btn.mail"), "menu:mail")},
		{btn(i18n.T(lang, "btn.miniapp"), "menu:miniapp"), btn(i18n.T(lang, "btn.cabinet"), "menu:cabinet")},
		{btn(i18n.T(lang, "btn.adminweb"), "menu:adminweb")},
		{btn(i18n.T(lang, "btn.rsimport"), "menu:rsimp")},
		{btn(i18n.T(lang, "btn.reconfig"), "menu:reconf")},
		homeRow(lang),
	})
}

// showUpdates — «Система → Обновление»: обновить, проверить, уведомления о
// новых версиях и канал.
func (a *App) showUpdates(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.mu.Lock()
	updOn := a.botCfg != nil && a.botCfg.UpdateCheck.Enabled
	a.mu.Unlock()
	updLabel, updState := i18n.T(lang, "btn.upd_notify_off"), i18n.T(lang, "updates.off")
	if updOn {
		updLabel, updState = i18n.T(lang, "btn.upd_notify_on"), i18n.T(lang, "updates.on")
	}
	a.sendKBSection(ctx, chatID, assets.SectionAdminStats, i18n.T(lang, "updates.title", a.channelName(lang), updState), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.update"), "menu:update"), btn(i18n.T(lang, "btn.check_update"), "upd:check")},
		{btn(updLabel, "upd:toggle")},
		{btn(i18n.T(lang, "btn.channel")+": "+a.channelName(lang), "upd:chan")},
		navBack(lang, "menu:system"),
	})
}

func (a *App) squadDisplay(ctx context.Context) (string, string) {
	a.mu.Lock()
	var activeInt []string
	extUUID := ""
	if a.botCfg != nil {
		activeInt = append([]string(nil), a.botCfg.Plan.ActiveInternalSquads...)
		extUUID = a.botCfg.Plan.ExternalSquadUUID
	}
	a.mu.Unlock()
	return a.squadNames(ctx, activeInt, extUUID)
}

func (a *App) squadNames(ctx context.Context, activeInt []string, extUUID string) (string, string) {
	a.mu.Lock()
	panel := a.panel
	lang := i18n.Fallback
	if a.botCfg != nil && a.botCfg.Language != "" {
		lang = a.botCfg.Language
	}
	a.mu.Unlock()

	names := map[string]string{}
	if panel != nil {
		if ints, err := panel.ListSquads(ctx); err == nil {
			for _, s := range ints {
				names[s.UUID] = s.Name
			}
		}
		if exts, err := panel.ListExternalSquads(ctx); err == nil {
			for _, s := range exts {
				names[s.UUID] = s.Name
			}
		}
	}
	disp := func(uuid string) string {
		if n, ok := names[uuid]; ok && n != "" {
			return n
		}
		return uuid
	}
	var ints []string
	for _, u := range activeInt {
		ints = append(ints, disp(u))
	}
	internalCSV := strings.Join(ints, ", ")
	if internalCSV == "" {
		internalCSV = i18n.T(lang, "admin.none")
	}
	externalName := i18n.T(lang, "admin.none")
	if extUUID != "" {
		externalName = disp(extUUID)
	}
	return internalCSV, externalName
}

func (a *App) startReconfigure(ctx context.Context, chatID int64) {
	a.mu.Lock()
	var base model.BotConfig
	// Именно копия: обычное присваивание оставляет карты и слайсы общими с живым
	// конфигом, и мастер переустановки правил бы работающего бота ещё до
	// сохранения — да ещё и без замка. Ошибку копии глотать нельзя молча, но и
	// падать здесь незачем: пустой конфиг мастер просто спросит заново.
	if cp, err := a.botCfg.Clone(); err != nil {
		a.log.Warn("копия конфига для мастера переустановки не снята", "err", err)
	} else if cp != nil {
		base = *cp
	}
	w := &wizard{step: stepDB, cfg: base, reconfig: true}
	a.wiz[chatID] = w
	a.mu.Unlock()
	// Незавершённое ожидание ввода из другого раздела снимаем: админ ушёл
	// сюда, значит тот ввод брошен. Иначе первый же текст в мастере будет
	// принят за ответ тому разделу — мастер погаснет на середине, а текст
	// уедет не туда.
	a.getUI(chatID).adminInput = ""
	a.gotoDB(ctx, chatID, w)
}

// cancelReconfigure aborts an in-progress reconfigure wizard and returns to the
// System menu (rendered in place on the same banner).
func (a *App) cancelReconfigure(ctx context.Context, chatID int64) {
	a.mu.Lock()
	delete(a.wiz, chatID)
	a.mu.Unlock()
	a.showSystem(ctx, chatID)
}

func bannerInputFor(section string) models.InputFile {
	if b := assets.Bytes(section); len(b) > 0 {
		return &models.InputFileUpload{Filename: section + ".jpg", Data: bytes.NewReader(b)}
	}
	return &models.InputFileUpload{Filename: "welcome.jpg", Data: bytes.NewReader(defaultBanner)}
}

func (a *App) welcomeContent(name string) (models.InputFile, string, []models.MessageEntity) {
	a.mu.Lock()
	var w model.WelcomeConfig
	lang := i18n.Fallback
	if a.botCfg != nil {
		w = a.botCfg.Welcome
		if a.botCfg.Language != "" {
			lang = a.botCfg.Language
		}
	}
	a.mu.Unlock()

	var photo models.InputFile
	switch {
	case w.ImageFileID != "":
		photo = &models.InputFileString{Data: w.ImageFileID}
	case w.ImageURL != "":
		photo = &models.InputFileString{Data: w.ImageURL}
	default:
		photo = &models.InputFileUpload{Filename: "welcome.jpg", Data: bytes.NewReader(defaultBanner)}
	}

	caption := w.Text
	var ents []models.MessageEntity
	if caption == "" {
		caption = i18n.T(lang, "menu.welcome", name)
	} else if len(w.Entities) > 0 {
		_ = json.Unmarshal(w.Entities, &ents)
	}
	return photo, caption, ents
}

func (a *App) showMenu(ctx context.Context, chatID int64, isAdmin bool, name string) {
	a.ensureHomeKey(ctx, chatID)
	a.showMenuNote(ctx, chatID, isAdmin, name, "")
}

// showMenuNote — главное меню со строкой note над ним (итог обновления).
// Нижнюю кнопку «Главная» не ставит: итогу обновления она не нужна — у админа
// она уже есть, а служебное сообщение для неё мелькало между «обновляем» и
// главной.
func (a *App) showMenuNote(ctx context.Context, chatID int64, isAdmin bool, name, note string) {
	isAdmin = isAdmin && !a.inPreview(chatID)
	// Гейт согласия на входе стоит здесь, а не только в enterHome: в меню
	// ведёт и кнопка «🏠 На главную» с любого экрана, включая сами документы.
	if !isAdmin && a.legalStartRequired(ctx, chatID) {
		a.getUI(chatID).pendingLegalHome = true
		a.askLegal(ctx, chatID)
		return
	}
	lang := a.botLang()
	photo, caption, ents := a.welcomeContent(name)
	var rows [][]models.InlineKeyboardButton
	if isAdmin {
		caption = i18n.T(lang, "menu.admin_title")
		ents = nil
		rows = a.adminMenuRows(lang)
		photo = bannerInputFor(assets.SectionAdminStats)
		ctx = withAdminClosed(ctx)
	} else {
		rows = a.clientMenuRows(ctx, chatID, lang)
		if a.inPreview(chatID) {
			caption, ents, rows = a.previewMenu(lang, caption, ents, rows)
		}
	}
	if note != "" && len(ents) == 0 {
		caption = note + "\n\n" + caption
	}
	if len(ents) == 0 {
		caption = a.applyPremium(caption)
	}
	a.sendBanner(ctx, chatID, photo, caption, ents, models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (a *App) clientMenuRows(ctx context.Context, chatID int64, lang string) [][]models.InlineKeyboardButton {
	var rows [][]models.InlineKeyboardButton
	custom := a.menuButtonRows(ctx, chatID)
	top := a.menuButtonsCfg().Top
	if top {
		rows = append(rows, custom...)
	}
	rows = append(rows, a.navRow(ctx, chatID))
	if row := a.buyTrafficRow(ctx, chatID); row != nil {
		rows = append(rows, row)
	}
	if row := a.miniAppButtonRow(lang); row != nil {
		rows = append(rows, row)
	}
	if a.referralCfg().Enabled {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.referral"), "menu:ref")})
	}
	if row := a.legalMenuRow(lang); row != nil {
		rows = append(rows, row)
	}
	if !top {
		rows = append(rows, custom...)
	}
	return append(rows, a.contactRows()...)
}

func (a *App) registerUser(ctx context.Context, chatID int64, firstName, username string) {
	if a.store != nil {
		_ = a.store.UpsertUser(ctx, chatID)
		_ = a.store.SetUserInfo(ctx, chatID, username, firstName)
		a.reconcileWhitelist(ctx, chatID)
	}
	if a.guardNewUser(ctx, chatID, firstName, username) {
		return
	}
	if a.syncPanelAccount(ctx, chatID) {
		if u, _ := a.store.GetUser(ctx, chatID); u != nil && u.SubExpireAt != "" {
			lang := a.lang(chatID)
			a.notify(ctx, chatID, i18n.T(lang, "sync.linked", formatExpire(u.SubExpireAt, lang)))
		}
	}
	// Согласие при первом входе: новичок — как раз тот, кому документы и
	// показывают, поэтому гейт стоит и здесь, а не только в enterHome.
	if a.legalStartRequired(ctx, chatID) {
		a.getUI(chatID).pendingLegalHome = true
		a.askLegal(ctx, chatID)
		return
	}
	a.showMenu(ctx, chatID, false, displayName(a.lang(chatID), firstName, username))
}

func (a *App) onMenu(ctx context.Context, chatID int64, val string, isAdmin bool, firstName, username string) {
	name := displayName(a.lang(chatID), firstName, username)
	// Уход в меню отменяет ожидание секрета доступа к панели: см. clearPanelInput.
	a.clearPanelInput(chatID)
	switch val {
	case "buy":
		a.showPlans(ctx, chatID)
	case "renew":
		// Продление ведёт на СВОЙ тариф: подписчику тарифа по ссылке витрина
		// «Базового» продала бы чужие условия (или отказала бы вовсе).
		a.showRenew(ctx, chatID)
	case "topup":
		if a.legalGateOrAsk(ctx, chatID) {
			return
		}
		a.showTopUp(ctx, chatID)
	case "wallet":
		if isAdmin {
			a.showWalletAdmin(ctx, chatID)
		}
	case "balance":
		a.showBalance(ctx, chatID)
	case "ref":
		a.showReferral(ctx, chatID)
	case "refadmin":
		if isAdmin {
			a.showReferralAdmin(ctx, chatID)
		}
	case "broadcast":
		if isAdmin {
			a.showBroadcast(ctx, chatID)
		}
	case "promo":
		if a.legalGateOrAsk(ctx, chatID) {
			return
		}
		a.showPromoUser(ctx, chatID)
	case "promoadmin":
		if isAdmin {
			a.showPromoAdmin(ctx, chatID)
		}
	case "moynalog":
		if isAdmin {
			a.showMoyNalogAdmin(ctx, chatID)
		}
	case "platega":
		if isAdmin {
			a.showPlategaAdmin(ctx, chatID)
		}
	case "yoomoney":
		if isAdmin {
			a.showYooMoneyAdmin(ctx, chatID)
		}
	case "heleket":
		if isAdmin {
			a.showHeleketAdmin(ctx, chatID)
		}
	case "tribute":
		if isAdmin {
			a.showTributeAdmin(ctx, chatID)
		}
	case "analytics":
		if isAdmin {
			a.showAnalytics(ctx, chatID)
		}
	case "mysubs":
		a.showMySubs(ctx, chatID)
	case "autopay":
		a.showAutoPay(ctx, chatID)
	case "access":
		if isAdmin {
			a.showAccess(ctx, chatID)
		}
	case "home":
		a.showMenu(ctx, chatID, isAdmin, name)
	case "register":
		a.registerUser(ctx, chatID, firstName, username)
	case "status":
		if isAdmin {
			a.handleStatus(ctx, chatID)
		}
	case "p2p":
		if isAdmin {
			a.showP2PAdmin(ctx, chatID)
		}
	case "emoji":
		if isAdmin {
			a.showEmojiGrid(ctx, chatID)
		}
	case "welcome":
		if isAdmin {
			a.showWelcomeAdmin(ctx, chatID)
		}
	case "welcome_sections":
		if isAdmin {
			a.showSectionBanners(ctx, chatID)
		}
	case "subdomain":
		if isAdmin {
			a.showSubdomain(ctx, chatID, "")
		}
	case "panelauth":
		if isAdmin {
			a.showPanelAuth(ctx, chatID, "")
		}
	case "apilog":
		if isAdmin {
			a.showAPILog(ctx, chatID, 0)
		}
	case "webhooks":
		if isAdmin {
			a.showWebhooksAdmin(ctx, chatID)
		}
	case "notify":
		if isAdmin {
			a.showNotifyAdmin(ctx, chatID)
		}
	case "cryptobot":
		if isAdmin {
			a.showCryptoBotAdmin(ctx, chatID)
		}
	case "squads":
		if isAdmin {
			a.showSquads(ctx, chatID)
		}
	case "trial":
		if isAdmin && !a.inPreview(chatID) {
			a.showTrialAdmin(ctx, chatID)
		} else {
			if a.legalGateOrAsk(ctx, chatID) {
				return
			}
			a.activateTrial(ctx, chatID)
		}
	case "grace":
		if isAdmin {
			a.showGraceAdmin(ctx, chatID)
		}
	case "geo":
		if isAdmin {
			a.showGeoAdmin(ctx, chatID)
		}
	case "contacts":
		if isAdmin {
			a.showContacts(ctx, chatID)
		}
	case "update":
		if isAdmin {
			a.handleUpdate(ctx, chatID)
		}
	case "iface":
		if isAdmin {
			a.showIface(ctx, chatID)
		}
	case "webui":
		if isAdmin {
			a.showWebUIAdmin(ctx, chatID)
		}
	case "botlang":
		if isAdmin {
			a.showBotLang(ctx, chatID)
		}
	case "pay":
		if isAdmin {
			a.showPay(ctx, chatID)
		}
	case "payplans":
		if isAdmin {
			a.showPayPlans(ctx, chatID)
		}
	case "paymethods":
		if isAdmin {
			a.showPayMethods(ctx, chatID)
		}
	case "manage":
		if isAdmin {
			a.showMenu(ctx, chatID, true, name)
		}
	case "preview":
		if isAdmin {
			a.showMenu(ctx, chatID, false, name)
		}
	case "addsub":
		if isAdmin {
			a.showAddSubAdmin(ctx, chatID)
		}
	case "marketing":
		if isAdmin {
			a.showMarketing(ctx, chatID)
		}
	case "system":
		if isAdmin {
			a.showSystem(ctx, chatID)
		}
	case "adminweb":
		if isAdmin {
			a.showAdminCabinetSettings(ctx, chatID, "")
		}
	case "adminwebtoggle", "adminwebtg", "adminwebpwd", "adminweblogin", "adminwebpass", "adminwebpath", "adminweblogout":
		if isAdmin {
			a.adminCabinetAction(ctx, chatID, strings.TrimPrefix(val, "adminweb"))
		}
	case "updates":
		if isAdmin {
			a.showUpdates(ctx, chatID)
		}
	case "devices":
		if isAdmin {
			a.showDevicesAdmin(ctx, chatID)
		}
	case "miniapp":
		if isAdmin {
			a.showMiniAppAdmin(ctx, chatID)
		}
	case "miniapptoggle":
		if isAdmin {
			a.toggleMiniApp(ctx, chatID)
		}
	case "cabinet":
		if isAdmin {
			a.showCabinetAdmin(ctx, chatID)
		}
	case "rsimp":
		if isAdmin {
			a.showRSImport(ctx, chatID)
		}
	case "backup":
		if isAdmin {
			a.openBackupMenu(ctx, chatID)
		}
	case "cabtoggle":
		if isAdmin {
			a.toggleCabinet(ctx, chatID)
		}
	case "cabpath":
		if isAdmin {
			a.getUI(chatID).adminInput = "cab_path"
			a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "cabinet.ask_path"), "menu:cabinet")
		}
	case "cabapptg", "cabappem":
		if isAdmin {
			a.toggleCabinetApproval(ctx, chatID, val == "cabappem")
		}
	case "cabapprove":
		// Кнопка из старых сообщений: режим не меняет, показывает экран.
		if isAdmin {
			a.showCabinetAdmin(ctx, chatID)
		}
	case "cabtitle":
		if isAdmin {
			a.getUI(chatID).adminInput = "cab_title"
			a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "cabinet.ask_title"), "menu:cabinet")
		}
	case "cabdesc":
		if isAdmin {
			a.getUI(chatID).adminInput = "cab_desc"
			a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "cabinet.ask_desc"), "menu:cabinet")
		}
	case "cabfav":
		if isAdmin {
			a.getUI(chatID).adminInput = "cab_favicon"
			a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "cabinet.ask_favicon"), "menu:cabinet")
		}
	case "cabfp":
		if isAdmin {
			a.toggleCabinetAntiFP(ctx, chatID)
		}
	case "cabtgl":
		if isAdmin {
			a.toggleCabinetTGLogin(ctx, chatID)
		}
	case "cabchat":
		if isAdmin {
			a.getUI(chatID).adminInput = "cab_chat"
			a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "cabinet.ask_chat"), "menu:cabinet")
		}
	case "cabchatvis":
		if isAdmin {
			a.toggleCabinetChatAll(ctx, chatID)
		}
	case "cablogout":
		if isAdmin {
			a.logoutAllSessions(ctx, chatID)
		}
	case "mail":
		if isAdmin {
			a.showMailAdmin(ctx, chatID)
		}
	case "mailtoggle":
		if isAdmin {
			a.toggleMail(ctx, chatID)
		}
	case "mailmode":
		if isAdmin {
			a.cycleMailMode(ctx, chatID)
		}
	case "mailtls":
		if isAdmin {
			a.cycleMailTLS(ctx, chatID)
		}
	case "mailtest":
		if isAdmin {
			a.sendTestMail(ctx, chatID)
		}
	case "mailfrom", "mailfromname", "mailhost", "mailuser", "mailpass", "mailapiurl", "mailapikey":
		if isAdmin {
			a.getUI(chatID).adminInput = "mail_" + strings.TrimPrefix(val, "mail")
			a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "mail.ask_"+strings.TrimPrefix(val, "mail")), "menu:mail")
		}
	case "reconf":
		if isAdmin {
			a.startReconfigure(ctx, chatID)
		}
	case "users":
		if isAdmin {
			a.showUsers(ctx, chatID, 0)
		}
	case "stars":
		if isAdmin {
			a.showStarsAdmin(ctx, chatID)
		}
	case "yookassa":
		if isAdmin {
			a.showYooKassaAdmin(ctx, chatID)
		}
	case "plans":
		if isAdmin {
			a.showPlansAdmin(ctx, chatID, 0)
		}
	case "pricing":
		if isAdmin {
			// Старый экран цен убран: кнопки из старых переписок ведут в
			// редактор цен «Базового» — то же содержимое, один источник истины.
			a.showPlanPricing(ctx, chatID, model.PlanCodeBase)
		}
	case "payments":
		if isAdmin {
			a.showPayments(ctx, chatID, 0)
		}
	}
}

func (a *App) showWelcomeAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "welcome.title"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "welcome.btn_image"), "wel:img"), btn(i18n.T(lang, "welcome.btn_text"), "wel:txt")},
		{btn(i18n.T(lang, "btn.back"), "menu:iface"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

func (a *App) onWelcome(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	ui := a.getUI(chatID)
	cancel := [][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.cancel"), "wel:cancel")}}
	switch val {
	case "img":
		ui.welcomeAwait = "img"
		a.sendKB(ctx, chatID, i18n.T(lang, "welcome.ask_image"), cancel)
	case "txt":
		ui.welcomeAwait = "txt"
		a.sendKB(ctx, chatID, i18n.T(lang, "welcome.ask_text"), cancel)
	case "cancel":
		ui.welcomeAwait = ""
		a.showWelcomeAdmin(ctx, chatID)
	}
}

// setWelcomeImageURL сохраняет ссылку на баннер главной.
//
// Текст, который не является ссылкой, Telegram трактует как file_id и
// отвечает «wrong remote file identifier» — баннер не уходит, а вместе с ним
// не уходит и главное меню: со стороны это выглядит как «бот не запустился».
// Поэтому мусор сюда не пропускаем, а пустое значение сбрасывает картинку к
// встроенной.
func (a *App) setWelcomeImageURL(ctx context.Context, chatID int64, url string) {
	lang := a.lang(chatID)
	raw := strings.TrimSpace(url)
	if raw != "" && raw != "-" && raw != "—" {
		norm, ok := normalizeDocURL(raw)
		if !ok {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			// Ввод не сбрасываем: человек дошлёт правильную ссылку или фото.
			a.sendKB(ctx, chatID, i18n.T(lang, "welcome.bad_image"), [][]models.InlineKeyboardButton{
				{btn(i18n.T(lang, "btn.cancel"), "wel:cancel")},
			})
			return
		}
		raw = norm
	} else {
		raw = ""
	}
	a.getUI(chatID).welcomeAwait = ""
	a.interfaceConfigSaved(ctx, chatID, a.AdminWebSetWelcome(ctx, "image_url", raw))
	a.showWelcomeAdmin(ctx, chatID)
}

func (a *App) setWelcomeImageFile(ctx context.Context, chatID int64, fileID string) {
	a.getUI(chatID).welcomeAwait = ""
	err := a.editWelcome(ctx, func(w *model.WelcomeConfig) error {
		w.ImageFileID, w.ImageURL = fileID, ""
		return nil
	})
	a.interfaceConfigSaved(ctx, chatID, err)
	a.showWelcomeAdmin(ctx, chatID)
}

func (a *App) setWelcomeText(ctx context.Context, chatID int64, m *models.Message) {
	a.getUI(chatID).welcomeAwait = ""
	ents, _ := json.Marshal(m.Entities)
	err := a.editWelcome(ctx, func(w *model.WelcomeConfig) error {
		w.Text, w.Entities = m.Text, ents
		return nil
	})
	a.interfaceConfigSaved(ctx, chatID, err)
	a.showWelcomeAdmin(ctx, chatID)
}

func (a *App) showEmojiGrid(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	m := a.premiumMap()
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, "emoji.title"))
	sb.WriteString("\n")
	for _, e := range botEmojis {
		mark := ""
		if _, ok := m[e.E]; ok {
			mark = " ✅"
		}
		sb.WriteString("\n" + e.E + mark + " — " + e.Use)
	}

	var rows [][]models.InlineKeyboardButton
	var row []models.InlineKeyboardButton
	for _, e := range botEmojis {
		label := e.E
		if _, ok := m[e.E]; ok {
			label = e.E + "✅"
		}
		row = append(row, btn(label, "emo:set:"+e.E))
		if len(row) == 4 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "menu:iface"), btn(i18n.T(lang, "btn.home"), "menu:home")})
	a.sendIfaceKB(ctx, chatID, sb.String(), rows)
}

func (a *App) onEmoji(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	action, arg, _ := strings.Cut(val, ":")
	switch action {
	case "set":
		a.getUI(chatID).awaitEmojiFor = arg
		a.sendKB(ctx, chatID, i18n.T(lang, "emoji.ask_one", arg),
			[][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.cancel"), "emo:done")}})
	case "done":
		a.getUI(chatID).awaitEmojiFor = ""
		a.showEmojiGrid(ctx, chatID)
	}
}

func (a *App) setEmojiFor(ctx context.Context, chatID int64, m *models.Message) {
	ui := a.getUI(chatID)
	target := ui.awaitEmojiFor
	ui.awaitEmojiFor = ""
	var id string
	for _, e := range m.Entities {
		if e.Type == models.MessageEntityTypeCustomEmoji && e.CustomEmojiID != "" {
			id = e.CustomEmojiID
			break
		}
	}
	if id == "" {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.showEmojiGrid(ctx, chatID)
		return
	}
	a.interfaceConfigSaved(ctx, chatID, a.AdminWebSetEmoji(ctx, target, id))
	a.showEmojiGrid(ctx, chatID)
}
