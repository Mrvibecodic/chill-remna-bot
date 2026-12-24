package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/storage"
)

func (a *App) saveBotConfig(ctx context.Context) error {
	if err := a.saveConfigOnly(ctx); err != nil {
		setTelegramAuditConfigStatus(ctx, telegramAuditFailed)
		return err
	}
	// Сохранение конфига — момент, когда тариф и сетка цен могли разойтись,
	// поэтому синхронизация висит здесь, а не на каждом из девяти десятков
	// вызывающих. Направление выбирает флаг тарифа: ведомый «Базовый»
	// пересобирается из сетки, ведущий — зеркалит сетку собой
	// (см. internal/app/plans_sync.go).
	if _, err := a.syncPlansConfig(ctx); err != nil {
		a.log.Warn("тариф «Базовый» не синхронизирован", "err", err)
		setTelegramAuditConfigStatus(ctx, telegramAuditPartial)
	} else {
		setTelegramAuditConfigStatus(ctx, telegramAuditOK)
	}
	return nil
}

// saveConfigOnly пишет конфиг в базу БЕЗ синхронизации тарифа. Отдельно от
// saveBotConfig, потому что зеркало (plans_sync.go) сохраняет конфиг, уже держа
// замок тарифов, — хвост с синхронизацией взял бы его повторно.
func (a *App) saveConfigOnly(ctx context.Context) error {
	// В хранилище едет копия, снятая под замком: раньше туда уходил живой
	// конфиг, и обход его карт (JSON) шёл уже без замка — одновременно с записью
	// в те же карты из админки, а это смерть процесса без возможности перехвата
	// (см. model.BotConfig.SnapshotJSON).
	//
	// Снимок и запись идут под cfgSaveMu: снимок без сериализации записи ничего
	// не гарантирует — два сохранения могли доехать до базы в обратном порядке, и
	// в базе оставалось состояние, снятое раньше. Сохранение конфига зовут и
	// фоновые пути (проверка обновлений, ротация карт при заявке на перевод),
	// так что «оба сохранения из одного обработчика» здесь неверно.
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	return a.saveConfigHeld(ctx)
}

// saveConfigHeld — то же, но вызывающий уже держит cfgSaveMu.
func (a *App) saveConfigHeld(ctx context.Context) error {
	// Во время восстановления базы и до перезапуска в памяти лежит СТАРЫЙ
	// конфиг: записать его — значит затереть только что восстановленный.
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	st := a.store
	raw, err := a.botCfg.SnapshotJSON()
	a.mu.Unlock()
	// Разбор снимка обратно в конфиг — уже без общего замка бота: под ним же
	// лежат хранилище, панель и состояния экранов, и берут его на каждом
	// сообщении.
	cfg, derr := model.ConfigFromJSON(raw)
	if err == nil {
		err = derr
	}
	if err != nil {
		return fmt.Errorf("копия конфига: %w", err)
	}
	if cfg == nil || st == nil {
		return fmt.Errorf("бот не настроен")
	}
	return st.SaveConfig(ctx, cfg)
}

func (a *App) p2pConfig() model.P2PConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.P2PConfig{}
	}
	return a.botCfg.P2P
}

// p2pOpenForAll сообщает, выдаются ли реквизиты перевода всем без ручного
// одобрения админом (опция «включить всем» на экране настроек P2P).
func (a *App) p2pOpenForAll() bool {
	cfg := a.p2pConfig()
	return cfg.Enabled && cfg.OpenForAll
}

// p2pAllowed сообщает, можно ли этому пользователю выдать реквизиты: способ
// включён И (перевод открыт всем ИЛИ админ одобрил конкретного пользователя).
//
// Проверка включённости стоит именно здесь, а не только при отрисовке кнопок:
// одобрение выдаётся навсегда, а выключают способ как раз тогда, когда карты
// сменились или направление закрылось. Без неё любой ранее одобренный по
// кнопке из старой переписки, из мини-аппа или из кабинета продолжал получать
// АКТУАЛЬНЫЕ реквизиты и заводить заявки — деньги уходили на карту, которую
// уже не смотрят.
func (a *App) p2pAllowed(u *model.User) bool {
	if !a.p2pConfig().Enabled {
		return false
	}
	if a.p2pOpenForAll() {
		return true
	}
	return u != nil && u.P2PApproved
}

// p2pAllowedFor — допуск к переводу для аккаунта tgID. «Перевод всем без
// одобрения» распространяется на Telegram-аккаунты; e-mail-аккаунту кабинета
// (отрицательный id) заводится без подтверждения почты, поэтому ему реквизиты
// выдаются только после ручного одобрения — иначе карты вытягиваются
// регистрацией на любой ящик.
func (a *App) p2pAllowedFor(tgID int64, u *model.User) bool {
	if tgID < 0 {
		return a.p2pConfig().Enabled && u != nil && u.P2PApproved
	}
	return a.p2pAllowed(u)
}

// showPlans — витрина: список доступных покупателю тарифов. Единственный
// видимый тариф открывается сразу карточкой (без лишнего клика — так живёт
// типичная установка с одним «Базовым»).
func (a *App) showPlans(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)

	if a.trialLockNotice(ctx, chatID) {
		return
	}

	if a.legalRequired(ctx, chatID) {
		a.askLegal(ctx, chatID)
		return
	}
	// Первая точка гейта доступности — сама витрина: она строится только из
	// тарифов, доступных этому покупателю. Создание счёта и финализация
	// проверяют то же самое ещё раз.
	plans, anySellable, err := a.storefrontPlans(ctx, chatID)
	if err != nil {
		a.log.Warn("витрина: тарифы не прочитаны", "err", err, "user", chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	// Свой тариф в режиме «по ссылке» витрина прячет, но продлевать его
	// человек вправе в любой день — как в мини-аппе.
	if own := a.ownLinkPlan(ctx, a.userPlanCode(ctx, chatID)); own != nil {
		plans = append(plans, *own)
	}
	switch {
	case len(plans) == 1:
		a.showPlanOfferView(ctx, chatID, &plans[0], offerView{promo: true})
		return
	case len(plans) == 0 && anySellable:
		// Продаваемые тарифы есть, но все закрыты от этого покупателя.
		a.sendKB(ctx, chatID, i18n.T(lang, "buy.not_available"), [][]models.InlineKeyboardButton{promoRow(lang), homeRow(lang)})
		return
	case len(plans) == 0:
		a.sendKB(ctx, chatID, i18n.T(lang, "buy.no_plans"), [][]models.InlineKeyboardButton{promoRow(lang), homeRow(lang)})
		return
	}

	var rows [][]models.InlineKeyboardButton
	for i := range plans {
		p := &plans[i]
		label := planTitle(lang, p)
		if p.IsTraffic() {
			t := trafficTerms(p)
			if s := i18n.T(lang, "buy.traffic_price", a.trafficPriceLabel(p, t.Price, t.Stars)); s != "" {
				label += " · " + s
			}
		} else if from, months := planMinPrice(p); from != "" {
			// Приписку админ может убрать в «Текстах бота» — тогда без
			// разделителя. Срок рядом с ценой: самая низкая цена — не всегда
			// месячная.
			price := from + curSuffix(planCurrencyOr(p, a.pricing().Currency)) + termSuffix(lang, months)
			if s := i18n.T(lang, "buy.from_price", price); s != "" {
				label += " · " + s
			}
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "plo:"+p.Code)})
	}
	rows = append(rows, promoRow(lang), homeRow(lang))
	a.sendKBSection(ctx, chatID, assets.SectionBuySubscription, i18n.T(lang, "buy.choose_tariff"), rows)
}

// storefrontPlans — тарифы, которые видит этот покупатель: включённые, с
// продаваемыми сроками, доступные ему и не скрытые «по ссылке». anySellable
// говорит, есть ли вообще продаваемые тарифы (чтобы отличать пустую витрину
// от закрытой).
func (a *App) storefrontPlans(ctx context.Context, tgID int64) (visible []model.Plan, anySellable bool, err error) {
	plans, err := a.planList(ctx)
	if err != nil {
		return nil, false, err
	}
	// Строки «Базового» может не быть только из-за сбоя стартовой синхронизации
	// (или в тестах с чистым хранилищем) — витрина при этом не имеет права
	// пустеть: собираем его из сетки конфига, как это делает editPlanPricing.
	hasBase := false
	for i := range plans {
		if plans[i].Code == model.PlanCodeBase {
			hasBase = true
			break
		}
	}
	if !hasBase {
		a.mu.Lock()
		syn := basePlanFrom(a.botCfg, nil)
		a.mu.Unlock()
		if syn != nil {
			plans = append([]model.Plan{*syn}, plans...)
		}
	}
	for i := range plans {
		p := &plans[i]
		if !p.Enabled || !planSellsAnything(p) {
			continue
		}
		anySellable = true
		if model.NormalizeAvailability(p.Availability) == model.PlanAvailLink {
			continue
		}
		if !a.planAccessibleFor(ctx, p, tgID) {
			continue
		}
		visible = append(visible, *p)
	}
	return visible, anySellable, nil
}

// planSellsAnything — есть ли у тарифа хоть один продаваемый срок.
func planSellsAnything(p *model.Plan) bool {
	if p.IsTraffic() {
		return trafficPlanSells(p)
	}
	if !p.KnownKind() {
		return false
	}
	return planDurationsOnSale(p) > 0
}

// planDurationsOnSale — сколько сроков тариф продаёт: срок с непустой базовой
// ценой, тот же признак, по которому срок рисуют витрина и мини-апп. Срок со
// стёртой базовой ценой в тарифе остаётся — снятый с продажи, со своими
// переопределениями цен и лимитов, которые вернутся вместе с ценой, — но
// проданным не считается.
func planDurationsOnSale(p *model.Plan) int {
	n := 0
	for i := range p.Durations {
		if p.Durations[i].Months > 0 && p.Durations[i].Base != "" {
			n++
		}
	}
	return n
}

// planMinPrice — минимальная базовая цена тарифа для подписи «от …».
func planMinPrice(p *model.Plan) (string, int) {
	best := int64(-1)
	out, months := "", 0
	for i := range p.Durations {
		d := &p.Durations[i]
		if d.Months <= 0 || d.Base == "" {
			continue
		}
		k, ok := rubToKopecks(d.Base)
		if !ok {
			continue
		}
		if best < 0 || k < best {
			best = k
			out, months = d.Base, d.Months
		}
	}
	return out, months
}

// termSuffix — за какой срок цена: «/мес», «/3 мес».
func termSuffix(lang string, months int) string {
	switch {
	case months == 1:
		return i18n.T(lang, "buy.per_mo")
	case months > 1:
		return i18n.T(lang, "buy.per_n_mo", months)
	}
	return ""
}

// planCurrencyOr — валюта тарифа или запасная (валюта сетки). Через
// curSymbol: в поле мог попасть мусор до того, как появилась проверка при
// вводе, а печатается это в подписи кнопки.
func planCurrencyOr(p *model.Plan, fallback string) string {
	if p.Currency != "" {
		return curSymbol(p.Currency)
	}
	return curSymbol(fallback)
}

const popularThreshold = 10

func (a *App) onBuyPlan(ctx context.Context, chatID int64, val string) {
	mo, err := strconv.Atoi(val)
	if err != nil || !a.periodOnSale(mo) || !a.baseSaleAllowed(ctx, chatID) {
		// Кнопка витрины присылает только сроки, которые продаются. Всё
		// остальное — либо подделанные callback-данные (на postgres такое ещё
		// и не влезает в колонку), либо нажатие на старом экране по сроку,
		// который админ снял с продажи, либо тариф, недоступный этому
		// покупателю (вторая точка гейта — витрина покажет отказ сама).
		a.noticeThen(ctx, chatID, i18n.T(a.lang(chatID), "buy.period_gone"), func() { a.showPlans(ctx, chatID) })
		return
	}
	// Выбор срока пишем в базу: экран со способами оплаты переживает рестарт
	// бота, и память процесса тут не носитель (см. internal/app/plans.go).
	//
	// Не записалось — дальше не идём. Экран способов подписан ценами, и
	// показать его после несостоявшейся записи значит предложить оплату по
	// прошлому выбору: человек нажал «1 месяц», а счёт выставился бы на год.
	if err := a.setBuyIntent(ctx, chatID, model.PlanCodeBase, mo, a.saleBase(baseSale(mo))); err != nil {
		a.log.Warn("намерение покупки не сохранено", "err", err, "user", chatID)
		a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "err.storage"))
		return
	}
	a.showMethods(ctx, chatID, mo)
}

// showMethods рисует экран способов оплаты для ЯВНО переданного срока — тот же
// срок, который только что записан в намерение покупки. Перечитывать его из
// базы здесь нельзя: расхождение между подписью кнопок и тем, что уйдёт в счёт,
// — это молчаливая продажа не того срока.
func (a *App) showMethods(ctx context.Context, chatID int64, months int) {
	a.showMethodsSale(ctx, chatID, baseSale(months))
}

// showMethodsSale — тот же экран для явно переданной продажи: у тарифа по
// ссылке цены берутся из его строки, у «Базового» — из сетки конфига.
func (a *App) showMethodsSale(ctx context.Context, chatID int64, s *sale) {
	lang := a.lang(chatID)
	a.mu.Lock()
	var p2p model.P2PConfig
	var stars model.StarsConfig
	var yk model.YooKassaConfig
	var cb model.CryptoBotConfig
	if a.botCfg != nil {
		p2p = a.botCfg.P2P
		stars = a.botCfg.Stars
		yk = a.botCfg.YooKassa
		cb = a.botCfg.CryptoBot
	}
	a.mu.Unlock()
	base := a.saleBase(s)
	// Способы, считающие в валюте сетки (баланс, CryptoBot, Heleket, Platega),
	// тариф в другой валюте не продают — их кнопки прячутся, счёт всё равно не
	// выставится.
	gridCur := a.saleGridCurrency(s)
	// Чат — это Telegram: способы, снятые с него в «Доступности», не
	// показываются.
	tg := func(method string) bool { return a.payShown(method, false) }

	var rows [][]models.InlineKeyboardButton
	// У каждой кнопки — своя цена: без проверки P2P выдавал бы реквизиты с
	// пустой суммой, а Stars вёл в тупик «оплата звёздами недоступна».
	if p2p.Enabled && tg(model.PayMethodP2P) && base != "" && a.saleFiat(s, model.PayMethodP2P) != "" && gridCur {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "method.p2p_btn", methodName(lang, model.PayMethodP2P)), "method:p2p")})
	}
	if yk.Enabled && tg(model.PayMethodYooKassa) && base != "" && a.saleFiat(s, model.PayMethodYooKassa) != "" && a.ykSaleCurrencyOK(s) {
		label := i18n.T(lang, "method.yk_btn", methodName(lang, model.PayMethodYooKassa), a.saleFiat(s, model.PayMethodYooKassa)+curSuffix(a.curFor(model.PayMethodYooKassa)))
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "method:yk")})
	}
	if stars.Enabled && tg(model.PayMethodStars) && a.saleStars(s) > 0 && (base != "" || s.traffic()) {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "method.stars_btn", methodName(lang, model.PayMethodStars), a.saleStars(s)), "method:stars")})
	}
	// CryptoBot принимает не любую фиатную валюту: с чужой счёт не выставится,
	// и кнопка вела бы в отказ.
	_, cbCurOK := cbFiat(a.pricing().Currency)
	if cb.Enabled && tg(model.PayMethodCryptoBot) && base != "" && gridCur && cbCurOK {
		label := i18n.T(lang, "method.cb_btn", methodName(lang, model.PayMethodCryptoBot), base+curSuffix(curSymbol(a.hlCurrency())))
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "method:cb")})
	}
	if a.plConfig().Enabled && tg(model.PayMethodPlatega) && a.saleFiat(s, model.PayMethodPlatega) != "" && gridCur && a.plGridCurrencyOK() {
		label := i18n.T(lang, "method.pl_btn", methodName(lang, model.PayMethodPlatega), a.saleFiat(s, model.PayMethodPlatega)+curSuffix(curRUB))
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "method:pl")})
	}
	if a.hlConfig().Enabled && tg(model.PayMethodHeleket) && base != "" && gridCur {
		label := i18n.T(lang, "method.hl_btn", methodName(lang, model.PayMethodHeleket), base+curSuffix(curSymbol(a.hlCurrency())))
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "method:hl")})
	}
	// ЮMoney — только рубли и только при публичном адресе бота (ymSellable).
	if a.ymSellable() && tg(model.PayMethodYooMoney) && a.saleFiat(s, model.PayMethodYooMoney) != "" && gridCur && a.plGridCurrencyOK() {
		label := i18n.T(lang, "method.ym_btn", methodName(lang, model.PayMethodYooMoney), a.saleFiat(s, model.PayMethodYooMoney)+curSuffix(curRUB))
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "method:ym")})
	}
	// Tribute продаёт тариф своей подпиской: кнопка есть у тарифа с
	// привязанной подпиской (у «Базового» — со ссылкой оплаты). Сравнивается
	// код: «Базовый» с витрины приходит строкой тарифа, а не пустым Plan.
	if url, _ := a.tributeOffer(lang, s.Plan, s.planCode()); url != "" && tg(model.PayMethodTribute) {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "method.trb_btn", methodName(lang, model.PayMethodTribute)), "method:trb")})
	}

	bal := a.userBalance(ctx, chatID)
	if k, ok := rubToKopecks(base); ok && k > 0 && bal >= k && gridCur {
		payBtn := []models.InlineKeyboardButton{btn(i18n.T(lang, "balance.btn_pay", kopecksToRub(k)), "method:bal")}
		rows = append([][]models.InlineKeyboardButton{payBtn}, rows...)
	}
	if len(rows) == 0 && !gridCur {
		// Настоящая причина: тариф в одной валюте, а оплата настроена в
		// другой. Раньше здесь показывалось «способы оплаты ещё не настроены»
		// — при настроенных способах.
		a.sendPayKB(ctx, chatID, i18n.T(lang, "buy.currency_mismatch",
			curSymbol(a.saleCurrency(s)), curSymbol(a.pricing().Currency)),
			[][]models.InlineKeyboardButton{navBack(lang, cbPlanBack)})
		return
	}
	if len(rows) == 0 {
		empty := [][]models.InlineKeyboardButton{}
		if a.topUpOpen(false) {
			empty = append(empty, []models.InlineKeyboardButton{btn(i18n.T(lang, "balance.btn_topup"), "menu:topup")})
		}
		a.sendPayKB(ctx, chatID, i18n.T(lang, "buy.no_methods"), append(empty, navBack(lang, cbPlanBack)))
		return
	}

	if a.topUpOpen(false) {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "balance.btn_topup"), "menu:topup")})
	}
	back := cbPlanBack
	if s.Pack != nil {
		back = cbTrafficPacks
	}
	rows = append(rows, navBack(lang, back))
	caption := i18n.T(lang, "buy.choose_method", kopecksToRub(bal))
	if s.traffic() {
		caption = i18n.T(lang, "buy.traffic_line", html.EscapeString(trafficInvoiceDesc(lang, a.saleSnapshot(s))), a.trafficPriceLabel(s.Plan, base, a.saleStars(s))) + "\n\n" + caption
	}
	// Смена тарифа: показываем зачёт остатка теми же цифрами, которые применит
	// финализация, — человек должен видеть сдвиг срока ДО оплаты.
	if cred := a.switchCreditFor(ctx, chatID, s); cred != 0 {
		caption = i18n.T(lang, "buy.switch_days", cred) + "\n\n" + caption
	}
	if line := a.saleCountriesLine(ctx, lang, s); line != "" {
		caption = line + "\n\n" + caption
	}
	// Документы сервиса на экране оплаты: платёжные провайдеры требуют, чтобы
	// покупатель видел их ДО оплаты, а не только один раз при согласии.
	if foot := a.legalPayFooter(lang); foot != "" {
		caption += "\n\n" + foot
		// У документа без ссылки в приписке остаётся одно название — открыть
		// его должно быть чем. Кнопка встаёт перед «На главную», а не поверх
		// способов оплаты.
		if row := a.legalPayRow(lang); row != nil {
			rows = append(rows[:len(rows)-1], row, rows[len(rows)-1])
		}
	}
	a.sendPayKB(ctx, chatID, caption, rows)
}

// chatMethodFull — код кнопки способа в чате → способ оплаты.
var chatMethodFull = map[string]string{
	"p2p":   model.PayMethodP2P,
	"stars": model.PayMethodStars,
	"yk":    model.PayMethodYooKassa,
	"cb":    model.PayMethodCryptoBot,
	"pl":    model.PayMethodPlatega,
	"ym":    model.PayMethodYooMoney,
	"hl":    model.PayMethodHeleket,
	"trb":   model.PayMethodTribute,
}

func (a *App) onMethod(ctx context.Context, chatID int64, val string) {
	// Вторая точка гейта документов: кнопка способа оплаты могла пролежать в
	// переписке с прошлого раза, а согласие за это время могли сбросить или
	// гейт включить (тот же порядок, что у гейта доступности тарифа).
	if a.legalRequired(ctx, chatID) {
		a.askLegal(ctx, chatID)
		return
	}
	// Кнопка могла пролежать в переписке, а способ за это время сняли с
	// Telegram: вместо счёта — свежий список способов.
	if m, ok := chatMethodFull[val]; ok && !a.payShown(m, false) {
		if s := a.saleOrAskPrice(ctx, chatID, false); s != nil {
			a.showMethodsSale(ctx, chatID, s)
		}
		return
	}
	switch val {
	case "bal":
		a.payFromBalance(ctx, chatID)
	case "p2p":
		a.startP2P(ctx, chatID)
	case "stars":
		a.startStars(ctx, chatID)
	case "yk":
		a.startYooKassa(ctx, chatID)
	case "cb":
		a.startCryptoBot(ctx, chatID)
	case "pl":
		a.startPlatega(ctx, chatID)
	case "ym":
		a.startYooMoney(ctx, chatID)
	case "hl":
		a.startHeleket(ctx, chatID)
	case "trb":
		a.startTribute(ctx, chatID)
	}
}

func (a *App) startP2P(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	_ = a.store.UpsertUser(ctx, chatID)
	u, err := a.store.GetUser(ctx, chatID)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "перевод", err))
		return
	}
	if !a.p2pAllowed(u) {
		a.sendHome(ctx, chatID, i18n.T(lang, "p2p.need_approval"))
		a.notifyAdminUserRequest(ctx, chatID)
		return
	}
	a.issueCard(ctx, chatID)
}

// p2pRequestNotifyGap — как часто один и тот же человек может дозваться до
// админа. Совсем запрещать повтор нельзя: если админ пропустил заявку, человек
// должен иметь возможность напомнить о себе.
const p2pRequestNotifyGap = 24 * time.Hour

// notifyAdminUserRequest зовёт админа одобрить доступ к переводу.
//
// Уведомление шлётся ДО создания заявки — у неодобренного заявки нет по
// определению, поэтому ограничение «одна открытая заявка на человека» этот
// путь не закрывает. Без дедупликации каждое нажатие «Перевод на карту»
// давало админу отдельное сообщение с кнопками: чат забивался, а бот упирался
// в лимиты Telegram и переставал доставлять обычные уведомления всем.
func (a *App) notifyAdminUserRequest(ctx context.Context, userID int64) {
	now := time.Now()
	a.thrMu.Lock()
	if a.p2pReqNotified == nil {
		a.p2pReqNotified = map[int64]time.Time{}
	}
	// Карта копится всю жизнь процесса — подрезаем протухшее, чтобы
	// долгоживущий бот не тёк памятью.
	for k, t := range a.p2pReqNotified {
		if now.Sub(t) > p2pRequestNotifyGap {
			delete(a.p2pReqNotified, k)
		}
	}
	last, seen := a.p2pReqNotified[userID]
	if seen && now.Sub(last) < p2pRequestNotifyGap {
		a.thrMu.Unlock()
		return
	}
	a.p2pReqNotified[userID] = now
	a.thrMu.Unlock()

	// Заявка не записалась — ограничитель снимаем: следующая попытка
	// человека должна поставить её в очередь, а не молча пропасть.
	if err := a.recordAccessRequest(ctx, model.AdminAccessRequestP2P, userID); err != nil {
		a.thrMu.Lock()
		if a.p2pReqNotified[userID] == now {
			delete(a.p2pReqNotified, userID)
		}
		a.thrMu.Unlock()
	}
	lang := a.lang(a.cfg.AdminID)
	id := strconv.FormatInt(userID, 10)
	a.notifyKB(ctx, a.cfg.AdminID, i18n.T(lang, "admin.user_request", a.userLabelByID(ctx, userID)), [][]models.InlineKeyboardButton{{
		btn(i18n.T(lang, "admin.btn_user_ok"), "adm:uok:"+id),
		btn(i18n.T(lang, "admin.btn_user_no"), "adm:uno:"+id),
	}})
}

func (a *App) issueCard(ctx context.Context, chatID int64) {
	s := a.saleOrAsk(ctx, chatID)
	if s == nil {
		return
	}
	_ = a.issueCardSale(ctx, chatID, s)
}

func (a *App) issueCardSale(ctx context.Context, chatID int64, s *sale) error {
	lang := a.lang(chatID)
	card, price, reqID, err := a.prepareP2PCardSale(ctx, chatID, s)
	if err != nil {
		var busy *p2pBusyErr
		if errors.As(err, &busy) {
			a.showOpenP2P(ctx, chatID, busy.req)
			return err
		}
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "перевод", err))
		return err
	}
	idStr := strconv.FormatInt(reqID, 10)
	text := i18n.T(lang, "p2p.card", s.Months, price+curSuffix(curRUB), card)
	if s.traffic() {
		text = i18n.T(lang, "p2p.card_traffic", html.EscapeString(trafficInvoiceDesc(lang, a.saleSnapshot(s))), price+curSuffix(curRUB), card)
	}
	a.sendKB(ctx, chatID, withPayNote(lang, model.PayMethodP2P, text),
		[][]models.InlineKeyboardButton{{
			btn(i18n.T(lang, "p2p.paid_btn"), "p2p:paid:"+idStr),
			btn(i18n.T(lang, "btn.cancel"), "p2p:cancel:"+idStr),
		}})
	return nil
}

// nextP2PCardIdx — индекс следующей карты. Счётчик живёт в памяти процесса и
// на диск не пишется.
//
// Раньше он лежал в конфиге, и каждая выдача реквизитов переписывала ВЕСЬ
// конфиг: три сериализации, шифрование и UPSERT — на горячем пути платежа, да
// ещё и безусловно, даже когда ротация выключена и индекс не менялся. Заодно
// это тянуло за собой синхронизацию тарифа с сеткой цен.
//
// Цена решения: после перезапуска ротация начинается сначала, а не продолжает
// круг. Ротация нужна, чтобы размазывать поток по картам в пределах дня, — на
// этом рестарты не сказываются. Мультиинстанса у бота нет по конструкции:
// длинный опрос Telegram не переживёт двух процессов на одном токене.
//
// Вызывать под a.mu (читает cfg, полученный под тем же замком).
func (a *App) nextP2PCardIdx(p2p model.P2PConfig) int {
	if !p2p.Rotate || len(p2p.Cards) < 2 {
		return 0
	}
	n := a.p2pRotate.Add(1) - 1
	return int(n % uint64(len(p2p.Cards)))
}

func (a *App) prepareP2PCardSale(ctx context.Context, chatID int64, s *sale) (card, price string, reqID int64, err error) {
	months := s.Months
	// Цена продажи считается до захвата замка: saleFiat сам берёт a.mu, когда
	// продаётся «Базовый» по сетке.
	price = a.saleFiat(s, model.PayMethodP2P)
	// Заявка и карточка P2P подписаны рублями: тариф в другой валюте переводом
	// не продаётся (кнопка спрятана, это защита от устаревшего экрана).
	if !a.saleGridCurrency(s) {
		return "", "", 0, errors.New("для этого срока не задана цена")
	}
	a.mu.Lock()
	p2p := a.botCfg.P2P
	if len(p2p.Cards) == 0 {
		a.mu.Unlock()
		return "", "", 0, errUserText(i18n.T(a.lang(chatID), "p2p.no_cards"))
	}
	if price == "" {
		// Заявка с пустой суммой — это «переведите сколько-нибудь»: человек
		// платит наугад, а админ подтверждает выдачу полного срока. Проверка
		// до ротации карт: иначе отказ сдвигал бы очередь реквизитов впустую.
		a.mu.Unlock()
		return "", "", 0, errors.New("для этого срока не задана цена")
	}
	a.mu.Unlock()

	if a.store == nil {
		return "", "", 0, errors.New("storage unavailable")
	}
	// Одна незакрытая заявка на человека. Повторное нажатие возвращает ТУ ЖЕ
	// заявку и ТЕ ЖЕ реквизиты: человек мог уже перевести деньги на выданную
	// карту, и подсовывать ему следующую по ротации нельзя. Заодно это снимает
	// весь класс злоупотребления — раньше каждое нажатие плодило строку в базе
	// и отдельное сообщение админу с кнопками, без всякого ограничения.
	//
	// Автоматически старую заявку НЕ отменяем: деньги по ней могли уже уйти.
	// Захотел другую сумму — на карточке есть кнопка отмены.
	if open, oerr := a.store.OpenP2PRequest(ctx, chatID); oerr == nil && open != nil {
		// Незакрытое пополнение под покупку не подставляем: перевод по нему
		// ушёл бы в подписку вместо баланса.
		if open.IsTopUp() {
			return "", "", 0, &p2pBusyErr{req: open}
		}
		if open.Snapshot.IsTraffic() || s.traffic() {
			if !sameTrafficDeal(open.Snapshot, s) {
				return "", "", 0, &p2pBusyErr{req: open}
			}
		}
		if open.Card != "" {
			a.payLog(ctx, model.PayMethodP2P, p2pExt(open.ID), chatID, "request_reused", "months=%d price=%s", open.Months, open.Price)
			return open.Card, open.Price, open.ID, nil
		}
		// Заявка из времён без сохранённых реквизитов: карту не знаем, поэтому
		// выдаём по ротации, но заявку всё равно переиспользуем.
		a.mu.Lock()
		card = p2p.Cards[a.nextP2PCardIdx(p2p)]
		a.mu.Unlock()
		a.payLog(ctx, model.PayMethodP2P, p2pExt(open.ID), chatID, "request_reused", "months=%d price=%s (карта не сохранена)", open.Months, open.Price)
		return card, open.Price, open.ID, nil
	}

	a.mu.Lock()
	card = p2p.Cards[a.nextP2PCardIdx(p2p)]
	a.mu.Unlock()

	req := &model.P2PRequest{TelegramID: chatID, Months: months, Price: price, Status: model.P2PAwaiting, Card: card, Snapshot: a.saleSnapshot(s)}
	if s.traffic() {
		req.Months, req.Purpose = 0, trafficPurpose(req.Snapshot)
	}
	if err = a.store.CreateP2PRequest(ctx, req); err != nil {
		return "", "", 0, err
	}
	a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), chatID, "request_created", "plan=%s months=%d price=%s", s.planCode(), months, price)
	return card, price, req.ID, nil
}

// p2pBusyErr — у человека уже есть незакрытая заявка с другим назначением
// (покупка или пополнение). Подменять её нельзя: деньги по ней могли уже уйти.
type p2pBusyErr struct{ req *model.P2PRequest }

func (e *p2pBusyErr) Error() string {
	return "есть незакрытая заявка на перевод"
}

// showOpenP2P показывает человеку его незакрытую заявку вместо новой.
func (a *App) showOpenP2P(ctx context.Context, chatID int64, req *model.P2PRequest) {
	lang := a.lang(chatID)
	if req.Status == model.P2PSubmitted {
		a.sendHome(ctx, chatID, i18n.T(lang, "p2p.open_review"))
		return
	}
	a.sendKB(ctx, chatID, i18n.T(lang, "p2p.open_other")+"\n\n"+a.p2pUserCardText(lang, req), p2pUserRows(lang, req.ID))
}

// p2pUserCardText — реквизиты по заявке в том виде, в каком их видит клиент.
func (a *App) p2pUserCardText(lang string, req *model.P2PRequest) string {
	if req.IsTopUp() {
		return i18n.T(lang, "p2p.topup_card", req.Price+curSuffix(curRUB), a.p2pReqCard(req))
	}
	if req.Snapshot.IsTraffic() {
		return i18n.T(lang, "p2p.card_traffic", html.EscapeString(trafficInvoiceDesc(lang, req.Snapshot)), req.Price+curSuffix(curRUB), a.p2pReqCard(req))
	}
	return i18n.T(lang, "p2p.card", req.Months, req.Price+curSuffix(curRUB), a.p2pReqCard(req))
}

// p2pReqCard — реквизиты заявки. У заявок, созданных до того, как реквизиты
// стали сохраняться, их нет — показываем первую карту из настроек.
func (a *App) p2pReqCard(req *model.P2PRequest) string {
	if req.Card != "" {
		return req.Card
	}
	if cards := a.p2pConfig().Cards; len(cards) > 0 {
		return cards[0]
	}
	return ""
}

func p2pUserRows(lang string, id int64) [][]models.InlineKeyboardButton {
	idStr := strconv.FormatInt(id, 10)
	return [][]models.InlineKeyboardButton{{
		btn(i18n.T(lang, "p2p.paid_btn"), "p2p:paid:"+idStr),
		btn(i18n.T(lang, "btn.cancel"), "p2p:cancel:"+idStr),
	}}
}

// startP2PTopUp — пополнение баланса переводом на карту. Допуск общий с
// оплатой переводом: кому открыт перевод, тому открыто и пополнение.
func (a *App) startP2PTopUp(ctx context.Context, chatID, kopecks int64) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	_ = a.store.UpsertUser(ctx, chatID)
	u, err := a.store.GetUser(ctx, chatID)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "перевод", err))
		return
	}
	if !a.p2pAllowedFor(chatID, u) {
		a.sendHome(ctx, chatID, i18n.T(lang, "p2p.need_approval"))
		a.notifyAdminUserRequest(ctx, chatID)
		return
	}
	req, err := a.prepareP2PTopUp(ctx, chatID, kopecks)
	if err != nil {
		var busy *p2pBusyErr
		if errors.As(err, &busy) {
			a.showOpenP2P(ctx, chatID, busy.req)
			return
		}
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "перевод", err))
		return
	}
	// Открытая заявка на другую сумму — не выдаём её молча за новую.
	if req.Status == model.P2PSubmitted || req.Kopecks != kopecks {
		a.showOpenP2P(ctx, chatID, req)
		return
	}
	a.sendKB(ctx, chatID, withPayNote(lang, model.PayMethodP2P, a.p2pUserCardText(lang, req)), p2pUserRows(lang, req.ID))
}

// prepareP2PTopUp заводит заявку на пополнение переводом или возвращает уже
// открытую заявку на пополнение — с теми же реквизитами и суммой.
func (a *App) prepareP2PTopUp(ctx context.Context, chatID, kopecks int64) (*model.P2PRequest, error) {
	lang := a.lang(chatID)
	if kopecks <= 0 {
		return nil, errors.New("сумма пополнения не задана")
	}
	p2p := a.p2pConfig()
	if !p2p.Enabled {
		return nil, errUserText(i18n.T(lang, "topup.unavailable"))
	}
	if len(p2p.Cards) == 0 {
		return nil, errUserText(i18n.T(lang, "p2p.no_cards"))
	}
	if a.store == nil {
		return nil, errors.New("storage unavailable")
	}
	if open, oerr := a.store.OpenP2PRequest(ctx, chatID); oerr == nil && open != nil {
		if !open.IsTopUp() {
			return nil, &p2pBusyErr{req: open}
		}
		if open.Card == "" {
			a.mu.Lock()
			open.Card = p2p.Cards[a.nextP2PCardIdx(p2p)]
			a.mu.Unlock()
		}
		a.payLog(ctx, model.PayMethodP2P, p2pExt(open.ID), chatID, "request_reused", "topup kopecks=%d", open.Kopecks)
		return open, nil
	}
	a.mu.Lock()
	card := p2p.Cards[a.nextP2PCardIdx(p2p)]
	a.mu.Unlock()
	req := &model.P2PRequest{
		TelegramID: chatID, Price: kopecksToRub(kopecks), Status: model.P2PAwaiting, Card: card,
		Purpose: model.P2PPurposeTopUp, Kopecks: kopecks,
	}
	if err := a.store.CreateP2PRequest(ctx, req); err != nil {
		return nil, err
	}
	a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), chatID, "request_created", "topup kopecks=%d", kopecks)
	return req, nil
}

// sendAdminPhotoUpload forwards an uploaded image (bytes) to the admin chat.
func (a *App) sendAdminPhotoUpload(ctx context.Context, filename string, data []byte, caption string, rows [][]models.InlineKeyboardButton) {
	photo := &models.InputFileUpload{Filename: filename, Data: bytes.NewReader(data)}
	_, _ = a.msg.SendBanner(ctx, a.cfg.AdminID, photo, caption, nil, &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

// sendAdminDocUpload уводит админу загруженный из кабинета чек-файл (PDF).
func (a *App) sendAdminDocUpload(ctx context.Context, filename string, data []byte, caption string, rows [][]models.InlineKeyboardButton) {
	doc := &models.InputFileUpload{Filename: filename, Data: bytes.NewReader(data)}
	a.msg.SendDocumentKB(ctx, a.cfg.AdminID, doc, caption, &models.InlineKeyboardMarkup{InlineKeyboard: rows})
}

func (a *App) onP2PUser(ctx context.Context, chatID int64, val string) {
	action, arg, _ := strings.Cut(val, ":")
	id, _ := strconv.ParseInt(arg, 10, 64)
	switch action {
	case "paid":
		if id == 0 || a.store == nil {
			return
		}
		// Кнопка из старого сообщения не должна возвращать решённую или чужую
		// заявку на проверку.
		if r, e := a.store.GetP2PRequest(ctx, id); e != nil || r == nil || r.TelegramID != chatID ||
			(r.Status != model.P2PAwaiting && r.Status != model.P2PSubmitted) {
			a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "p2p.request_closed"))
			return
		}
		a.getUI(chatID).awaitShotReq = id
		a.send(ctx, chatID, i18n.T(a.lang(chatID), "p2p.send_screenshot"))
	case "cancel":
		a.p2pAdminMu.Lock()
		defer a.p2pAdminMu.Unlock()
		if id != 0 && a.store != nil {
			if r, e := a.store.GetP2PRequest(ctx, id); e == nil && r != nil && r.TelegramID == chatID &&
				(r.Status == model.P2PAwaiting || r.Status == model.P2PSubmitted) {
				r.Status = model.P2PRejected
				if err := a.store.UpdateP2PRequest(ctx, r); err == nil {
					a.removeP2PReceipt(id)
				}
				a.payLog(ctx, model.PayMethodP2P, p2pExt(id), chatID, "cancelled", "отменено пользователем")
			}
		}
		a.getUI(chatID).awaitShotReq = 0
		a.showMenu(ctx, chatID, chatID == a.cfg.AdminID, a.displayNameByID(ctx, chatID))
	}
}

func (a *App) handlePhoto(ctx context.Context, m *models.Message) {
	chatID := m.Chat.ID
	if !a.inPreview(chatID) && a.adminPhoto(ctx, chatID, m) {
		return
	}
	if !a.awaitingReceipt(ctx, chatID) {
		return
	}
	a.submitP2PReceipt(ctx, m, m.Photo[len(m.Photo)-1].FileID, false)
}

func (a *App) adminPhoto(ctx context.Context, chatID int64, m *models.Message) bool {
	ui := a.getUI(chatID)
	if ui.awaitLogo != "" && chatID == a.cfg.AdminID {
		ctx, finish := a.beginInterfaceMediaAudit(ctx, m, "input:logo")
		defer finish()
		ph := m.Photo[len(m.Photo)-1]
		a.setWebUILogoFile(ctx, chatID, ph.FileID, int64(ph.FileSize))
		return true
	}
	if ui.awaitSectionBanner != "" {
		ctx, finish := a.beginInterfaceMediaAudit(ctx, m, "input:banner")
		defer finish()
		section := ui.awaitSectionBanner
		ui.awaitSectionBanner = ""
		a.setSectionBannerFile(ctx, chatID, section, m.Photo[len(m.Photo)-1].FileID)
		return true
	}
	if ui.welcomeAwait == "img" {
		ctx, finish := a.beginInterfaceMediaAudit(ctx, m, "input:welcome")
		defer finish()
		a.setWelcomeImageFile(ctx, chatID, m.Photo[len(m.Photo)-1].FileID)
		return true
	}
	return false
}

// handleP2PDoc принимает чек об оплате, присланный файлом, а не фотографией:
// PDF из банковского приложения или ту же картинку, отправленную «без сжатия».
// Возвращает true, если сообщение разобрано здесь и дальше его вести не нужно.
func (a *App) handleP2PDoc(ctx context.Context, m *models.Message) bool {
	if m.Document == nil {
		return false
	}
	chatID := m.Chat.ID
	if !a.awaitingReceipt(ctx, chatID) {
		return false
	}
	mime := strings.ToLower(m.Document.MimeType)
	name := strings.ToLower(m.Document.FileName)
	ok := mime == "application/pdf" || strings.HasSuffix(name, ".pdf") ||
		strings.HasPrefix(mime, "image/") || hasImageExt(name)
	if !ok {
		a.send(ctx, chatID, i18n.T(a.lang(chatID), "p2p.bad_receipt"))
		return true
	}
	// Даже картинку-файлом пересылаем админу документом: file_id документа
	// Telegram в sendPhoto не принимает.
	a.submitP2PReceipt(ctx, m, m.Document.FileID, true)
	return true
}

func hasImageExt(name string) bool {
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp", ".heic", ".heif", ".bmp", ".gif"} {
		if strings.HasSuffix(name, ext) {
			return true
		}
	}
	return false
}

// receiptFallback — окно, в котором чек принимается по последней заявке
// пользователя, даже если ожидание в памяти потеряно.
const receiptFallback = 24 * time.Hour

// awaitingReceipt отвечает, ждём ли мы от пользователя чек об оплате, и при
// необходимости восстанавливает ожидание по базе. Флаг живёт в памяти, поэтому
// перезапуск бота между «✅ Я оплатил» и присланным чеком иначе съедал бы чек
// молча: заявка так и висела бы в ожидании, а админ ничего не получал.
func (a *App) awaitingReceipt(ctx context.Context, chatID int64) bool {
	ui := a.getUI(chatID)
	if ui.awaitShotReq != 0 {
		return true
	}
	if a.store == nil {
		return false
	}
	req, err := a.store.LastAwaitingP2PRequest(ctx, chatID)
	if err != nil || req == nil {
		return false
	}
	// Только свежая заявка: случайное фото через неделю после отменённой
	// покупки не должно уходить админу как оплата.
	t, perr := time.Parse(time.RFC3339, req.CreatedAt)
	if perr != nil || time.Since(t) > receiptFallback {
		return false
	}
	ui.awaitShotReq = req.ID
	return true
}

// submitP2PReceipt закрывает ожидание чека: сохраняет file_id, помечает заявку
// отправленной и уводит её админу. asDoc — чек пришёл файлом (PDF или картинка
// без сжатия), такой отправляем админу документом.
func (a *App) submitP2PReceipt(ctx context.Context, m *models.Message, fileID string, asDoc bool) {
	a.p2pAdminMu.Lock()
	defer a.p2pAdminMu.Unlock()
	chatID := m.Chat.ID
	ui := a.getUI(chatID)
	if ui.awaitShotReq == 0 || a.store == nil {
		return
	}
	reqID := ui.awaitShotReq
	req, err := a.store.GetP2PRequest(ctx, reqID)
	if err != nil || req == nil {
		return
	}
	if req.TelegramID != chatID || (req.Status != model.P2PAwaiting && req.Status != model.P2PSubmitted) {
		ui.awaitShotReq = 0
		a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "p2p.request_closed"))
		return
	}
	req.Screenshot = fileID
	req.Status = model.P2PSubmitted
	if err := a.store.UpdateP2PRequest(ctx, req); err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "перевод", err))
		return
	}
	a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), chatID, "screenshot_submitted", "ожидает проверки админом")
	ui.awaitShotReq = 0

	ui.p2pShotMsgID = m.ID

	lang := a.lang(chatID)
	doneKey := "p2p.submitted"
	if req.IsTopUp() {
		doneKey = "p2p.topup_submitted"
	}
	ui.p2pSubmitMsgID = a.msg.SendKB(ctx, chatID,
		a.applyPremium(i18n.T(lang, doneKey)),
		[][]models.InlineKeyboardButton{backHomeRow(lang)})
	a.notifyAdminPayment(ctx, req, fileID, asDoc)
}

// resendP2PCard возвращает админу карточку заявки с кнопками. Нужен там, где
// действие не выполнилось: кнопки уже удалены нажатием, а заявка осталась
// «на рассмотрении».
func (a *App) resendP2PCard(ctx context.Context, req *model.P2PRequest) {
	if req == nil {
		return
	}
	// Чек, загруженный через кабинет, лежит не в Telegram — фото по нему не
	// отправить, только текстовая карточка.
	if req.Screenshot == "" || req.Screenshot == "web" {
		lang := a.lang(a.cfg.AdminID)
		a.notifyKB(ctx, a.cfg.AdminID, a.p2pCardText(ctx, req, lang), p2pCardRows(lang, req))
		return
	}
	a.notifyAdminPayment(ctx, req, req.Screenshot, false)
}

func (a *App) p2pCardText(ctx context.Context, req *model.P2PRequest, lang string) string {
	if req.IsTopUp() {
		return i18n.T(lang, "admin.topup_caption", a.userLabelByID(ctx, req.TelegramID),
			req.Price+curSuffix(a.curFor(model.PayMethodP2P)), req.ID)
	}
	if req.Snapshot.IsTraffic() {
		return i18n.T(lang, "admin.payment_caption_traffic", a.userLabelByID(ctx, req.TelegramID),
			html.EscapeString(trafficInvoiceDesc(lang, req.Snapshot)), req.Price+curSuffix(a.curFor(model.PayMethodP2P)), req.ID)
	}
	return i18n.T(lang, "admin.payment_caption", a.userLabelByID(ctx, req.TelegramID),
		req.Months, req.Price+curSuffix(a.curFor(model.PayMethodP2P)), req.ID)
}

// p2pCardRows — кнопки карточки заявки у админа. У пополнения есть ещё правка
// суммы: клиент мог перевести не столько, сколько указал.
func p2pCardRows(lang string, req *model.P2PRequest) [][]models.InlineKeyboardButton {
	sid := strconv.FormatInt(req.ID, 10)
	rows := [][]models.InlineKeyboardButton{{
		btn(i18n.T(lang, "admin.btn_pay_ok"), "adm:pok:"+sid),
		btn(i18n.T(lang, "admin.btn_pay_no"), "adm:pno:"+sid),
	}}
	if req.IsTopUp() {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "admin.btn_pay_amount"), "adm:pamt:"+sid)})
	}
	return rows
}

func (a *App) notifyAdminPayment(ctx context.Context, req *model.P2PRequest, fileID string, asDoc bool) {
	lang := a.lang(a.cfg.AdminID)
	caption := a.p2pCardText(ctx, req, lang)
	rows := p2pCardRows(lang, req)
	if asDoc {
		a.notifyDoc(ctx, a.cfg.AdminID, &models.InputFileString{Data: fileID}, caption, rows)
		return
	}
	a.notifyPhoto(ctx, a.cfg.AdminID, fileID, caption, rows)
}

func (a *App) showP2PAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	p2p := a.p2pConfig()
	status := i18n.T(lang, "admin.off")
	if p2p.Enabled {
		status = i18n.T(lang, "admin.on")
	}
	rot := i18n.T(lang, "admin.no")
	if p2p.Rotate {
		rot = i18n.T(lang, "admin.yes")
	}
	openAll := i18n.T(lang, "admin.no")
	if p2p.OpenForAll {
		openAll = i18n.T(lang, "admin.yes")
	}
	text := i18n.T(lang, "admin.p2p_title", status, len(p2p.Cards), rot, curRUB, a.formatFiatPrices(model.PayMethodP2P)) +
		i18n.T(lang, "admin.p2p_open_block", openAll)
	a.sendPayKB(ctx, chatID, text, [][]models.InlineKeyboardButton{
		{toggleBtn(lang, p2p.Enabled, "adm:toggle"), btn(i18n.T(lang, "admin.btn_rotate"), "adm:rotate")},
		{btn(i18n.T(lang, "admin.btn_open_all"), "adm:openall")},
		{btn(i18n.T(lang, "admin.btn_cards"), "adm:cards"), btn(i18n.T(lang, "admin.btn_prices"), "adm:prices")},
		{btn(i18n.T(lang, "admin.btn_pending"), "adm:pending")},
		{btn(i18n.T(lang, "btn.back"), "menu:paymethods"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

// showP2PPending — заявки, ждущие решения. Пока экрана не было, заявку, чью
// карточку админ потерял (нажал «одобрить», а панель прилегла), нельзя было
// найти ничем: клиент при этом заперт — новую покупку переводом с открытой
// заявкой не начать.
func (a *App) showP2PPending(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	if a.store == nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	reqs, err := a.store.ListP2PRequestsByStatus(ctx, model.P2PSubmitted, 20)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "список заявок", err))
		return
	}
	if len(reqs) == 0 {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "admin.pending_none"),
			[][]models.InlineKeyboardButton{navBack(lang, "menu:p2p")})
		return
	}
	a.sendPayKB(ctx, chatID, i18n.T(lang, "admin.pending_title", len(reqs)),
		[][]models.InlineKeyboardButton{navBack(lang, "menu:p2p")})
	for i := range reqs {
		a.resendP2PCard(ctx, &reqs[i])
	}
}

func (a *App) onAdmin(ctx context.Context, chatID int64, val string, srcMsgID int) {
	action, arg, _ := strings.Cut(val, ":")

	switch action {
	case "uok", "uno", "pok", "pno", "wok", "wno":
		if srcMsgID != 0 {
			a.msg.Delete(ctx, chatID, srcMsgID)
		}
	}
	switch action {
	case "toggle", "openall", "rotate":
		err := a.editP2PSettings(ctx, func(cfg *model.P2PConfig) {
			switch action {
			case "toggle":
				cfg.Enabled = !cfg.Enabled
			case "openall":
				cfg.OpenForAll = !cfg.OpenForAll
			case "rotate":
				cfg.Rotate = !cfg.Rotate
			}
		})
		if a.telegramGatewaySaved(ctx, chatID, err) {
			a.showP2PAdmin(ctx, chatID)
		}
	case "pending":
		a.showP2PPending(ctx, chatID)
	case "cards":
		a.getUI(chatID).adminInput = "cards"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "admin.ask_cards"), "menu:p2p")
	case "cur":
		a.getUI(chatID).adminInput = "p2p_cur"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "admin.ask_currency"), "menu:p2p")
	case "prices":
		a.adminAskPriceMonth(ctx, chatID)
	case "price":
		mo, _ := strconv.Atoi(arg)
		ui := a.getUI(chatID)
		ui.adminInput = "price"
		ui.priceMonths = mo
		// Старый экран правит «Базовый»: контекст карточки тарифа здесь чужой.
		ui.planCode = ""
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "admin.ask_price", mo), "menu:p2p")
	case "uok":
		a.adminApproveUser(ctx, chatID, arg, true)
	case "uno":
		a.adminApproveUser(ctx, chatID, arg, false)
	case "wok":
		a.adminApproveWebUser(ctx, chatID, arg, true)
	case "wno":
		a.adminApproveWebUser(ctx, chatID, arg, false)
	case "pok":
		a.adminApprovePayment(ctx, chatID, arg)
	case "pamt":
		a.adminAskP2PAmount(ctx, chatID, arg, srcMsgID)
	case "pno":
		lang := a.lang(chatID)
		id, err := strconv.ParseInt(arg, 10, 64)
		if err != nil || id <= 0 {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "admin.not_found"))
			return
		}
		ui := a.getUI(chatID)
		resetPendingInputs(ui)
		ui.rejectReq = id
		a.send(ctx, chatID, i18n.T(lang, "admin.ask_reason"))
	}
}

func (a *App) adminAskPriceMonth(ctx context.Context, chatID int64) {
	var row []models.InlineKeyboardButton
	for _, mo := range model.PlanMonths {
		row = append(row, btn(strconv.Itoa(mo)+"м", "adm:price:"+strconv.Itoa(mo)))
	}
	lang := a.lang(chatID)
	a.sendKB(ctx, chatID, i18n.T(lang, "admin.ask_price_month"), [][]models.InlineKeyboardButton{row, navBack(lang, "menu:p2p")})
}

func (a *App) adminApproveUser(ctx context.Context, adminChat int64, arg string, ok bool) {
	uid, err := strconv.ParseInt(arg, 10, 64)
	if err != nil {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		return
	}
	alang := a.lang(adminChat)
	err = a.setP2PApprovalCore(ctx, uid, ok)
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.sendHome(ctx, adminChat, "❌ "+err.Error())
		return
	}
	if !ok {
		a.sendHome(ctx, adminChat, i18n.T(alang, "admin.user_denied"))
		return
	}
	a.sendHome(ctx, adminChat, i18n.T(alang, "admin.user_ok_done"))
}

func (a *App) adminApprovePayment(ctx context.Context, adminChat int64, arg string) {
	alang := a.lang(adminChat)
	id, err := strconv.ParseInt(arg, 10, 64)
	if err != nil || id <= 0 {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, adminChat, i18n.T(alang, "admin.not_found"))
		return
	}
	req, stage, err := a.approveP2PPaymentCore(ctx, id, "")
	setTelegramP2PDecisionOutcome(ctx, err)
	switch stage {
	case "missing":
		a.sendHome(ctx, adminChat, i18n.T(alang, "admin.not_found"))
	case "save":
		a.sendHome(ctx, adminChat, a.clientErr(ctx, adminChat, "одобрение заявки", err))
		a.resendP2PCard(ctx, req)
	case "topup":
		a.sendHome(ctx, adminChat, i18n.T(alang, "admin.topup_fail", err.Error()))
		a.resendP2PCard(ctx, req)
	case "provision":
		a.sendHome(ctx, adminChat, i18n.T(alang, "admin.provision_fail", err.Error()))
		a.resendP2PCard(ctx, req)
	case "partial":
		a.sendHome(ctx, adminChat, i18n.T(alang, "admin.p2p_partial"))
	default:
		a.sendHome(ctx, adminChat, i18n.T(alang, "admin.done"))
	}
}

func setTelegramP2PDecisionOutcome(ctx context.Context, err error) {
	if errors.Is(err, model.ErrP2PDecisionPartial) {
		setTelegramAuditStatus(ctx, telegramAuditPartial)
		return
	}
	setTelegramAuditError(ctx, err)
}

// approveP2PPaymentCore одобряет заявку. expectPrice — сумма, которую видел
// администратор ("" — не сверять: карточка в Telegram при смене суммы
// присылается заново, а старая удаляется).
func (a *App) approveP2PPaymentCore(ctx context.Context, id int64, expectPrice string) (*model.P2PRequest, string, error) {
	a.p2pAdminMu.Lock()
	defer a.p2pAdminMu.Unlock()
	if a.store == nil || id <= 0 {
		return nil, "missing", errors.New("storage unavailable")
	}
	req, err := a.store.GetP2PRequest(ctx, id)
	if err != nil || req == nil || req.Status != model.P2PSubmitted {
		return req, "missing", errors.New("request unavailable")
	}
	if expectPrice != "" && req.Price != expectPrice {
		return req, "missing", errP2PAmountChanged
	}
	// Пополнение без суммы и покупка без срока — битые заявки: одобрять их
	// нечем (покупка на 0 месяцев ушла бы в панель как продление «ни на что»).
	traffic := req.Snapshot.IsTraffic() && (req.Purpose == purposeTraffic || req.Purpose == purposePack)
	if (req.IsTopUp() && req.Kopecks <= 0) || (!req.IsTopUp() && !traffic && req.Months <= 0) {
		return req, "missing", errors.New("invalid request")
	}
	amount := req.Price + curSuffix(a.curFor(model.PayMethodP2P))
	// Состояние учётки в панели до выдачи: по нему после сбоя видно, дошло ли
	// продление. Панель не ответила — не начинаем: иначе исход был бы неизвестен
	// с самого начала.
	var before string
	if !req.IsTopUp() {
		var ok bool
		if before, ok = a.p2pPanelMark(ctx, req.TelegramID); !ok {
			return req, "provision", errors.New("панель недоступна")
		}
	}
	req.Status = model.P2PApproved
	req.DecidedAt = time.Now().UTC().Format(time.RFC3339)
	if err := a.store.UpdateP2PRequest(ctx, req); err != nil {
		return req, "save", err
	}
	a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), req.TelegramID, "approved", "подтверждено администратором")
	if req.IsTopUp() {
		if err := a.finalizeTopUp(ctx, req.TelegramID, req.Kopecks, model.PayMethodP2P, amount, p2pExt(req.ID)); err != nil {
			return a.rollbackP2PApproval(ctx, req, "topup", err)
		}
		a.cleanupP2PUser(ctx, req.TelegramID)
		return a.verifyP2PApprovalRecord(ctx, req, false)
	}
	var link, expireAt string
	var d dealDone
	if traffic {
		d, err = a.closeTrafficDeal(ctx, req.TelegramID, model.PayMethodP2P, amount, p2pExt(req.ID), req.Snapshot, false)
		link, expireAt = d.link, d.expireAt
	} else {
		link, expireAt, err = a.finalizePurchase(ctx, req.TelegramID, req.Months, model.PayMethodP2P, amount, p2pExt(req.ID), req.Snapshot)
	}
	if err != nil {
		if errors.Is(err, storage.ErrDuplicateExtID) {
			return a.verifyP2PApprovalRecord(ctx, req, false)
		}
		// Ответ панели мог потеряться уже после продления. Вернуть такую заявку
		// в очередь значит продлить второй раз при повторном решении, поэтому
		// в очередь она возвращается, только если учётка в панели не изменилась.
		if after, ok := a.p2pPanelMark(ctx, req.TelegramID); !ok || after != before {
			a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), req.TelegramID, "panel_unknown",
				"выдача не подтверждена, учётка в панели изменилась или не читается — заявка не возвращена в очередь: %v", err)
			return req, "partial", errors.Join(model.ErrP2PDecisionPartial, err)
		}
		// Кнопки карточки удаляются нажатием, а действие не выполнилось —
		// одобрить заявку стало бы негде, и она висела бы вечно: клиент при
		// этом заперт, новую покупку переводом с открытой заявкой не начать.
		// Возвращаем карточку.
		return a.rollbackP2PApproval(ctx, req, "provision", err)
	}
	a.cleanupP2PUser(ctx, req.TelegramID)
	switch {
	case traffic && !d.refunded:
		a.notifyTrafficDone(ctx, req.TelegramID, req.Snapshot, d)
	case !traffic:
		a.sendSubActive(ctx, req.TelegramID, link, expireAt)
	}
	return a.verifyP2PApprovalRecord(ctx, req, d.refunded)
}

// errP2PAmountChanged — сумма заявки изменилась после того, как её увидел
// администратор.
var errP2PAmountChanged = errors.New("сумма заявки изменилась")

// p2pPanelMark — срок, лимит и сброс трафика учётки в панели: по ним видно,
// дошла ли выдача. ok=false — панель не ответила.
func (a *App) p2pPanelMark(ctx context.Context, telegramID int64) (string, bool) {
	a.mu.Lock()
	panel := a.panel
	a.mu.Unlock()
	if panel == nil {
		return "no-panel", true
	}
	check, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	pu, err := panel.FindByTelegramID(check, telegramID)
	if err != nil {
		return "", false
	}
	if pu == nil {
		return "absent", true
	}
	return fmt.Sprintf("%s|%d|%s|%s", pu.ExpireAt, pu.TrafficLimit, pu.TrafficResetAt, pu.Status), true
}

func (a *App) rollbackP2PApproval(ctx context.Context, req *model.P2PRequest, stage string, cause error) (*model.P2PRequest, string, error) {
	pending := *req
	pending.Status, pending.DecidedAt = model.P2PSubmitted, ""
	retry, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := a.store.UpdateP2PRequest(retry, &pending); err != nil {
		a.log.Warn("p2p approval rollback failed", "request", req.ID, "err", err)
		return req, "partial", errors.Join(model.ErrP2PDecisionPartial, cause, err)
	}
	return &pending, stage, cause
}

func (a *App) verifyP2PApprovalRecord(ctx context.Context, req *model.P2PRequest, refunded bool) (*model.P2PRequest, string, error) {
	paid, err := a.store.PaymentByExtID(ctx, p2pExt(req.ID))
	if err != nil || !paid {
		// Settlement may have been deferred after a restore, or the panel
		// action may have completed before payment history was written.
		return req, "partial", errors.Join(model.ErrP2PDecisionPartial, err)
	}
	a.removeP2PReceipt(req.ID)
	if refunded {
		return req, "partial", model.ErrP2PDecisionPartial
	}
	return req, "done", nil
}

func sameTrafficDeal(open *model.PlanSnapshot, s *sale) bool {
	if !open.IsTraffic() || !s.traffic() {
		return false
	}
	return open.Code == s.planCode() && open.PackID == s.packID()
}

// adminAskP2PAmount — админ исправляет сумму пополнения до одобрения.
func (a *App) adminAskP2PAmount(ctx context.Context, chatID int64, arg string, srcMsgID int) {
	lang := a.lang(chatID)
	id, _ := strconv.ParseInt(arg, 10, 64)
	var req *model.P2PRequest
	if a.store != nil && id != 0 {
		req, _ = a.store.GetP2PRequest(ctx, id)
	}
	if !req.IsTopUp() || (req.Status != model.P2PAwaiting && req.Status != model.P2PSubmitted) {
		a.sendHome(ctx, chatID, i18n.T(lang, "admin.not_found"))
		return
	}
	ui := a.getUI(chatID)
	// Прочие ожидания ввода снимаем: иначе сумма ушла бы, например, причиной
	// отказа по заявке, если до этого админ нажал «Отклонить».
	resetPendingInputs(ui)
	ui.adminInput = "p2p_amt"
	ui.p2pAmtReq = id
	ui.p2pAmtMsg = srcMsgID
	a.askInput(ctx, chatID, i18n.T(lang, "admin.ask_p2p_amount", req.ID, req.Price+curSuffix(curRUB)), "")
}

// applyP2PAmount сохраняет исправленную сумму и присылает админу карточку
// заново: одобрение зачисляет ровно то, что в ней написано.
func (a *App) applyP2PAmount(ctx context.Context, chatID int64, text string) {
	lang := a.lang(chatID)
	ui := a.getUI(chatID)
	k, ok := parseRubInput(text)
	if !ok || k <= 0 {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.askInput(ctx, chatID, i18n.T(lang, "admin.p2p_amount_bad"), "")
		return
	}
	id, msgID := ui.p2pAmtReq, ui.p2pAmtMsg
	ui.adminInput, ui.p2pAmtReq, ui.p2pAmtMsg = "", 0, 0
	req, err := a.setP2PAmountCore(ctx, id, k)
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "сумма заявки", err))
		return
	}
	defer a.dropScreen(chatID, []int{msgID})
	if req.Status == model.P2PSubmitted {
		a.resendP2PCard(ctx, req)
		return
	}
	a.sendHome(ctx, chatID, i18n.T(lang, "admin.done"))
}

func (a *App) setP2PAmountCore(ctx context.Context, id, k int64) (*model.P2PRequest, error) {
	a.p2pAdminMu.Lock()
	defer a.p2pAdminMu.Unlock()
	if a.store == nil || id == 0 || k <= 0 {
		return nil, errors.New("invalid amount")
	}
	req, err := a.store.GetP2PRequest(ctx, id)
	if err != nil {
		return nil, err
	}
	if !req.IsTopUp() || (req.Status != model.P2PAwaiting && req.Status != model.P2PSubmitted) {
		return nil, errors.New("request unavailable")
	}
	old := req.Price
	changed, err := a.store.SetP2PAmount(ctx, id, kopecksToRub(k), k)
	if err != nil {
		return nil, err
	}
	if !changed {
		return nil, errors.New("request unavailable")
	}
	req.Kopecks = k
	req.Price = kopecksToRub(k)
	a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), req.TelegramID, "amount_changed", "сумма пополнения изменена админом: %s → %s ₽", old, req.Price)
	return req, nil
}

const finalizeLockShards = 64

func extLockIndex(s string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return int(h.Sum32() % finalizeLockShards)
}

// planSnapshot фиксирует условия, на которых сейчас продаётся срок months:
// лимиты, сквады и цену. Снимок снимается в момент ВЫСТАВЛЕНИЯ счёта и потом
// применяется при финализации — иначе правка конфига между «нажал купить» и
// «оплатил» меняла бы человеку условия задним числом.
func (a *App) planSnapshot(months int) *model.PlanSnapshot {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.planSnapshotLocked(months)
}

func (a *App) planSnapshotLocked(months int) *model.PlanSnapshot {
	s := &model.PlanSnapshot{Months: months}
	s.Code, s.Name = a.basePlanIdentLocked()
	if a.botCfg == nil {
		return s
	}
	pr := a.botCfg.Pricing
	// Цепочка сквадов повторяет исторический порядок: глобальный набор →
	// одиночный сквад P2P (легаси) → набор, заданный для конкретного срока.
	s.IntSquads = append([]string(nil), a.botCfg.Plan.ActiveInternalSquads...)
	s.ExtSquad = a.botCfg.Plan.ExternalSquadUUID
	if len(s.IntSquads) == 0 && a.botCfg.P2P.SquadUUID != "" {
		s.IntSquads = []string{a.botCfg.P2P.SquadUUID}
	}
	if sq := pr.SquadsInt[months]; len(sq) > 0 {
		s.IntSquads = append([]string(nil), sq...)
	}
	if e := pr.SquadsExt[months]; e != "" {
		s.ExtSquad = e
	}
	s.TrafficGB = pr.Traffic[months]
	s.DeviceLimit = pr.DeviceLimitFor(months)
	s.Strategy = pr.ResetStrategy()
	// Продана ли доп-подписка — часть условий сделки. Прямо из конфига и копии
	// «Базового», без addSubParams: мы под a.mu.
	sold := a.botCfg.AddSub.Enabled
	if a.basePlanRef != nil && model.NormalizeAddSubMode(a.basePlanRef.AddSub) == model.PlanAddSubOff {
		sold = false
	}
	s.AddSub = &sold
	if sold {
		s.AddSubTrafficGB, s.AddSubSquads = planAddSubTerms(a.basePlanRef)
	}
	s.Price = pr.Base[months]
	s.Currency = pr.Currency
	return s
}

// pendingSnapshot достаёт условия сделки из незакрытого счёта. Именно эта
// строка — носитель снимка для всех внешних платёжек: payload провайдера мы
// намеренно не меняем, чтобы предыдущий образ бота продолжал его понимать.
func (a *App) pendingSnapshot(ctx context.Context, extID string) *model.PlanSnapshot {
	st := a.storeRef()
	if st == nil || extID == "" {
		return nil
	}
	p, _ := st.PendingByExtID(ctx, extID)
	if p == nil {
		return nil
	}
	return p.Snapshot
}

// errOrphanPayment — счёт оплачен, а того, кому его выставляли, уже удалили.
// Для вызывающего это конец разбора: счёт закрыт, администратор извещён,
// повторять доставку незачем.
var errOrphanPayment = errors.New("оплата на удалённого пользователя")

const stageOrphanPaid = "orphan_paid"

// orphanInvoice — оплата по счёту, выставленному пользователю, которого с тех
// пор удалили. Выдавать нельзя: человек завёлся бы заново с подпиской, но без
// принятых документов, допуска к тарифам и вайтлиста. Удалять счета вместе с
// пользователем тоже нельзя: он мог оплатить уже после удаления, и тогда
// деньги списаны, услуги нет, следов нет. Поэтому счёт закрывается, а
// разбирается администратор.
//
// Проверка стоит в общей точке выдачи: оплату доносят вебхук, кнопка
// «Проверить оплату» и сверка, и ответ у всех троих обязан быть один.
// Пути без счёта (Stars, перевод на карту, баланс) сюда не попадают — там
// строки счёта нет, а пользователь существует по построению.
func (a *App) orphanInvoice(ctx context.Context, method, extID string, telegramID int64, amount string) bool {
	st := a.storeRef()
	if st == nil || extID == "" {
		return false
	}
	p, traffic := a.invoiceAny(ctx, st, extID)
	if p == nil {
		return false
	}
	if u, err := st.GetUser(ctx, telegramID); err != nil || u != nil {
		return false
	}
	resolveAny(ctx, st, p, traffic)
	// Платёжка повторяет доставку, сверка приходит следом — администратору
	// хватит одного сообщения. Отметка — в журнале: строка счёта к этому
	// моменту могла быть закрыта и раньше (истёк срок сверки).
	if logs, err := st.PayLogs(ctx, extID, 0, 0); err == nil {
		for i := range logs {
			if logs[i].ExtID == extID && logs[i].Stage == stageOrphanPaid {
				return true
			}
		}
	}
	a.payLog(ctx, method, extID, telegramID, stageOrphanPaid,
		"оплата пришла на удалённого пользователя: %s, purpose=%s", amount, p.Purpose)
	alang := a.lang(a.cfg.AdminID)
	a.notify(ctx, a.cfg.AdminID, i18n.T(alang, "admin.orphan_payment",
		escapeName(method), escapeName(extID), escapeName(amount), telegramID))
	a.log.Warn("оплата на удалённого пользователя", "method", method, "ext_id", extID)
	return true
}

// finalizePurchase выдаёт или продлевает подписку по оплаченному счёту. snap —
// условия сделки, снятые при выставлении счёта; nil означает «снять по
// текущему конфигу» (так ведут себя пути, где счёта не было, и строки,
// созданные до появления снимков).
func (a *App) finalizePurchase(ctx context.Context, telegramID int64, months int, method, amount, extID string, snap *model.PlanSnapshot) (string, string, error) {
	d, err := a.closeDeal(ctx, telegramID, months, method, amount, extID, snap, false)
	return d.link, d.expireAt, err
}

// dealDone — итог сделки для вызывающего.
type dealDone struct {
	link, expireAt string
	applied        *model.PlanSnapshot
	// autoPayMoved — включённое автосписание перешло на тариф этой сделки.
	autoPayMoved bool
	refunded     bool
	// manual — стоимость невыданного пакета на баланс не вернулась.
	manual bool
}

// closeDeal — сделка целиком: ядро выдачи и шаги после него, общие для
// покупки и выдачи администратором. grant — выдача: гейты доступности тарифа
// не проверяются (тариф выбрал администратор), остальное — как у покупки.
func (a *App) closeDeal(ctx context.Context, telegramID int64, months int, method, amount, extID string, snap *model.PlanSnapshot, grant bool) (dealDone, error) {
	var d dealDone
	if a.orphanInvoice(ctx, method, extID, telegramID, amount) {
		return d, errOrphanPayment
	}
	// Доступность тарифа оценивается по состоянию ДО покупки: после неё
	// человек уже «платил» и уже «на этом тарифе», и гейты «только новым» /
	// «только действующим» задним числом всегда сходились бы.
	breach := ""
	if !grant {
		breach = a.planGateBreach(ctx, telegramID, snapCodeOr(snap, model.PlanCodeBase))
	}
	link, expireAt, applied, err := a.finalizePurchaseCore(ctx, telegramID, months, method, amount, extID, snap, grant)
	d.link, d.expireAt, d.applied = link, expireAt, applied
	if err == nil {
		// Доп-подписка применяется ПОСЛЕ ядра: это ещё один поход в панель, а
		// ядро держит шардовый замок финализации — лишний HTTP-раунд под ним
		// тормозил бы доставку соседних оплат (у предпроверки Stars дедлайн).
		// Upsert идемпотентен, повторная доставка платежа безопасна. Оплата
		// уже продлила подписку и сбросила трафик A — трафик B идёт следом.
		a.syncAddSubSnap(ctx, telegramID, true, applied)
		// Автосписание следует за последней сделкой: купил другой тариф любым
		// способом — продлеваться должен ОН, а не молча возвращаться прежний.
		// Tribute продлевает подписку сам: автосписание картой рядом с ним
		// списывало бы второй раз за тот же срок.
		if method == model.PayMethodTribute {
			a.autoPayYield(ctx, telegramID, method, applied)
		} else {
			d.autoPayMoved = a.autoPayFollowPurchase(ctx, telegramID, applied)
		}
		// Третья точка гейта доступности: счёт оплачен, а тариф к этому моменту
		// стал покупателю недоступен. Подписка уже выдана по снимку (решение
		// владельца: деньги приняты — клиент получает то, за что платил), админ
		// узнаёт и разбирается. Вызов ПОСЛЕ ядра — по той же причине, что и
		// доп-подписка: чтения базы и поход в Telegram под замком не живут.
		if !grant {
			a.notifyPlanGateBreach(ctx, telegramID, applied, breach)
		}
	}
	return d, err
}

func (a *App) lockDeal(ctx context.Context, telegramID int64, method, extID string) (unlock func(), dup bool) {
	var ext *sync.Mutex
	if extID != "" {
		ext = &a.finalizeLk[extLockIndex(extID)]
		ext.Lock()
		if a.store != nil {
			if method == model.PayMethodStars {
				stage, err := a.store.StarsRefundStage(ctx, extID)
				if err != nil || stage != "" {
					ext.Unlock()
					a.payLog(ctx, method, extID, telegramID, "refund_guard", "выдача отложена до проверки возврата")
					return func() {}, true
				}
			}
			if done, _ := a.store.PaymentByExtID(ctx, extID); done {
				ext.Unlock()
				a.payLog(ctx, method, extID, telegramID, "duplicate", "платёж уже финализирован — пропуск")
				return func() {}, true
			}
		}
	}
	ulk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(telegramID, 10))]
	ulk.Lock()
	return func() {
		ulk.Unlock()
		if ext != nil {
			ext.Unlock()
		}
	}, false
}

// recordDeal пишет платёж — барьер идемпотентности. Не записался после выдачи:
// счёт гасится, иначе сверка выдавала бы снова каждые две минуты.
func (a *App) recordDeal(ctx context.Context, p *model.Payment, given string) error {
	if a.store == nil {
		return nil
	}
	err := a.store.AddPayment(ctx, p)
	for i := 0; i < 2 && err != nil && !errors.Is(err, storage.ErrDuplicateExtID); i++ {
		time.Sleep(200 * time.Millisecond)
		err = a.store.AddPayment(ctx, p)
	}
	if err == nil {
		return nil
	}
	if errors.Is(err, storage.ErrDuplicateExtID) && p.ExtID != "" {
		a.payLog(ctx, p.Method, p.ExtID, p.TelegramID, "duplicate", "платёж с этим ext_id уже записан")
		return err
	}
	a.payLog(ctx, p.Method, p.ExtID, p.TelegramID, "error", "%s, но платёж не записался (идемпотентность нарушена): %v", given, err)
	a.log.Error("add payment failed after retries", "err", err, "ext", p.ExtID)
	if p.ExtID != "" {
		a.resolveExt(ctx, a.store, p.ExtID)
	}
	alang := a.lang(a.cfg.AdminID)
	a.notify(ctx, a.cfg.AdminID, i18n.T(alang, "admin.payment_unrecorded", methodLabel(p.Method), p.ExtID, a.userLabelByID(ctx, p.TelegramID), p.Amount))
	return nil
}

// finalizePurchaseCore — ядро выдачи по сделке. grant — подписку выдаёт
// администратор без оплаты: та же выдача, зачёт и снимок, но без начислений
// рефереру, без чека и без чужого выбора срока.
func (a *App) finalizePurchaseCore(ctx context.Context, telegramID int64, months int, method, amount, extID string, snap *model.PlanSnapshot, grant bool) (string, string, *model.PlanSnapshot, error) {
	// Serialize duplicate deliveries of the same payment and bail before we touch
	// the panel if it's already been finalized (the panel extend happens below,
	// before the AddPayment idempotency barrier, so without this two concurrent
	// deliveries would each extend the subscription).
	//
	// Счёт до восстановления базы проверяется до замка: проверка ничего не
	// выдаёт, а список админу уходит по сети — ей под шардовым замком не место.
	if a.holdRestoredPayment(ctx, method, "", months, amount, telegramID, extID) {
		return "", "", nil, a.restoreHeldErr(telegramID)
	}
	// Пер-пользовательская сериализация (строго ПОСЛЕ шардов ext_id): два
	// разных платежа одного человека, финализируясь параллельно, считали бы
	// зачёт остатка от одного снимка — и конвертировали бы его дважды.
	unlock, dup := a.lockDeal(ctx, telegramID, method, extID)
	if dup {
		return "", "", nil, storage.ErrDuplicateExtID
	}
	defer unlock()
	a.mu.Lock()
	panel := a.panel
	if snap == nil {
		snap = a.planSnapshotLocked(months)
	}
	a.mu.Unlock()
	// Срок из счёта главнее того, что записано в снимке: снимок мог быть снят
	// на другой срок только из-за ошибки, и лишний рассинхрон здесь опаснее,
	// чем расхождение внутри снимка.
	snap.Months = months
	// Фактически уплаченная цена — в снимок: по ней считается зачёт остатка
	// при БУДУЩЕЙ смене тарифа (скидочные переопределения способа не должны
	// зачитываться по полной цене).
	// У Tribute валюта суммы — его собственная, а не валюта тарифа: рубли,
	// уплаченные за долларовый тариф, в Paid превратились бы в доллары.
	// Остальные способы подписывают сумму «₽» и в нерублёвой сетке, число в
	// ней — в валюте сетки, поэтому проверка только для Tribute.
	if paid := paidRub(amount); paid != "" && (method != model.PayMethodTribute || rubCurrency(snap.Currency)) {
		snap.Paid = paid
	}
	limits := remnawave.UserLimits{
		InternalSquads: snap.IntSquads,
		ExternalSquad:  snap.ExtSquad,
		TrafficBytes:   snap.TrafficBytes(),
		// Покупка всегда задаёт трафик: ноль здесь означает «безлимит», как и
		// написано в админке, и обязан уехать в панель нулём.
		TrafficSet:  true,
		DeviceLimit: snap.DeviceLimit,
		Strategy:    snap.Strategy,
	}
	a.payLog(ctx, method, extID, telegramID, "finalize", "months=%d amount=%s", months, amount)
	if panel == nil {
		a.payLog(ctx, method, extID, telegramID, "error", "панель не подключена")
		return "", "", nil, fmt.Errorf("панель не подключена")
	}
	// Смена тарифа: остаток старой сделки зачитывается днями по соотношению
	// цен (см. plans_switch.go). Обычное продление того же тарифа — ноль.
	// Снимок и конец срока читаются один раз: из них же считается оплаченное
	// окно нового снимка (BoughtDays).
	var prevSnap *model.PlanSnapshot
	prevExpire := ""
	if a.store != nil {
		if u, _ := a.store.GetUser(ctx, telegramID); u != nil {
			prevSnap, prevExpire = u.Snapshot, u.SubExpireAt
		}
	}
	// Человек в грейсе: срок в панели — конец грейса, а не оплаченного
	// периода. Новый срок считается от сегодня, остатка для зачёта нет.
	glk := a.graceLock(telegramID)
	glk.Lock()
	grace := a.graceForGrant(ctx, telegramID)
	if grace != nil {
		limits.FromToday = true
		prevExpire = grace.PaidExpire
	}
	// Зачёт обязан считаться по тому же концу срока, к которому его применит
	// панель. Зеркало бота с ней расходится (админ правил срок в панели, был
	// импорт, бонусные дни легли мимо бота) — и тогда «зачёт по соотношению
	// цен» превращался в подарок или в потерю. Панель спрашиваем только когда
	// зачёт вообще возможен; её отказ оставляет прежнее поведение.
	if grace == nil && prevSnap != nil && prevSnap.Code != "" && snap != nil && prevSnap.Code != snap.Code {
		if pu, perr := panel.FindByTelegramID(ctx, telegramID); perr == nil && pu != nil && pu.ExpireAt != "" {
			prevExpire = pu.ExpireAt
		}
	}
	extraDays := switchCredit(prevSnap, prevExpire, snap)
	snap.SwitchDays = extraDays
	limits.FromNow = prevSnap.IsTraffic()
	if extraDays != 0 {
		a.payLog(ctx, method, extID, telegramID, "switch_credit", "plan=%s days=%+d", snap.Code, extraDays)
	}
	// Оплаченное окно: остаток прежнего окна (при смене тарифа —
	// конвертированный) плюс купленные месяцы. Бонусные дни сюда не входят.
	snap.BoughtDays = boughtDaysAfter(prevSnap, prevExpire, snap, months, extraDays)
	snap.WindowPaidK = windowPaidAfter(prevSnap, prevExpire, snap)
	// Снимок с явной длительностью в днях выдаётся днями, а не календарными
	// месяцами: Tribute продаёт недельную подписку, и «месяцев × 30» превращало
	// неделю в месяц. Остальные способы Days не ставят и идут прежней веткой.
	// Поправка зачёта и нижняя граница «сейчас + купленное» — те же, что у
	// продления месяцами.
	var link, expireAt string
	var err error
	reset := true
	if snap.Days > 0 {
		reset = dayDealResets(prevSnap, prevExpire, snap)
		link, expireAt, err = panel.ExtendUserDays(ctx, telegramID, snap.Days, extraDays, limits, reset)
	} else {
		link, expireAt, err = panel.CreateOrUpdateUser(ctx, telegramID, months, extraDays, limits)
	}
	if err == nil && grace != nil {
		a.graceAfterGrant(ctx, panel, grace, limits, reset)
	}
	glk.Unlock()
	if err != nil {
		a.payLog(ctx, method, extID, telegramID, "panel_error", "%v", err)
		return "", "", nil, err
	}
	a.payLog(ctx, method, extID, telegramID, "panel_ok", "expire=%s", expireAt)
	link = a.rewriteSub(link)
	a.invalidateSubCache(telegramID)
	if err := a.recordDeal(ctx, &model.Payment{
		TelegramID: telegramID, Method: method, Months: months, Amount: amount, Status: model.PaymentPaid, ExtID: extID,
		Snapshot: snap,
	}, "подписка выдана"); err != nil {
		return "", "", nil, err
	}
	if a.store != nil {
		_ = a.store.SetSubExpiry(ctx, telegramID, expireAt, "paid")
		// Снимок действующей подписки: локальной сущности подписки у бота нет,
		// а знать проданные условия нужно и сверке лимитов, и бонусным дням.
		_ = a.store.SetUserSnapshot(ctx, telegramID, snap)
	}
	a.payLog(ctx, method, extID, telegramID, "done", "подписка выдана, ссылка отправляется")
	if grant {
		return link, expireAt, snap, nil
	}
	// Выбор срока отработал — убираем его, иначе кнопка способа оплаты на
	// старом экране продаст тот же срок ещё раз, минуя витрину.
	a.forgetBuyIntentFor(ctx, telegramID, months)
	a.grantReferralBonus(ctx, telegramID)
	a.creditReferralPercent(ctx, telegramID, amount)
	// Чек «Мой налог» — только по платежам ЮKassa: крипта и P2P в чек
	// самозанятого не идут, а оплата с баланса учтена при пополнении.
	if method == model.PayMethodYooKassa {
		a.fiscalize(parseAmountRub(amount), fmt.Sprintf("Подписка %d мес.", months))
	}
	return link, expireAt, snap, nil
}

func (a *App) handleAdminText(ctx context.Context, chatID int64, text string) {
	ui := a.getUI(chatID)
	lang := a.lang(chatID)

	// Пароль от присланного файла бэкапа — только когда другого ввода не ждём.
	if ui.adminInput == "" && ui.rejectReq == 0 && a.restorePassText(ctx, chatID, text) {
		return
	}

	if ui.rejectReq != 0 {
		id := ui.rejectReq
		ui.rejectReq = 0
		err := a.rejectP2PPaymentCore(ctx, id, text)
		setTelegramP2PDecisionOutcome(ctx, err)
		if errors.Is(err, model.ErrP2PDecisionPartial) {
			a.sendHome(ctx, chatID, i18n.T(lang, "admin.p2p_partial"))
			return
		}
		if err != nil {
			a.sendHome(ctx, chatID, i18n.T(lang, "admin.not_found"))
			return
		}
		a.sendHome(ctx, chatID, i18n.T(lang, "admin.done"))
		return
	}

	if a.graceInput(ctx, chatID, ui, text) {
		return
	}
	if a.geoInput(ctx, chatID, ui, text) {
		return
	}

	switch ui.adminInput {
	case "adminweb_login", "adminweb_pass":
		kind := ui.adminInput
		ui.adminInput = ""
		a.setAdminCabinetCredential(ctx, chatID, kind, text)
	case "adminweb_path":
		ui.adminInput = ""
		a.setAdminCabinetPath(ctx, chatID, text)
	case "bk_pass", "bk_chat", "bk_bot":
		a.applyBackupInput(ctx, chatID, ui.adminInput, text)
	case "p2p_amt":
		a.applyP2PAmount(ctx, chatID, text)
	case "tx_search":
		a.applyTextSearch(ctx, chatID, text)
	case "plan_name", "plan_desc", "plan_icon", "plan_addsub_name", "plan_addsub_desc":
		a.applyPlanText(ctx, chatID, ui.adminInput, text)
	case "plan_addsub_gb":
		a.applyPlanAddSubGB(ctx, chatID, text)
	case "plan_t_price", "plan_t_stars", "plan_t_gb", "plan_t_refgb":
		a.applyTrafficInput(ctx, chatID, ui.adminInput, text)
	case "plan_pk_add", "plan_pk_gb", "plan_pk_price", "plan_pk_stars":
		a.applyPackInput(ctx, chatID, ui.adminInput, text)
	case "plan_access":
		a.applyPlanAccessInput(ctx, chatID, text)
	case "cards":
		ui.adminInput = ""
		cards := splitTrim(text, ";")
		err := a.editP2PSettings(ctx, func(cfg *model.P2PConfig) { cfg.Cards = cards })
		if a.telegramGatewaySaved(ctx, chatID, err) {
			a.showP2PAdmin(ctx, chatID)
		}
	case "price", "baseprice", "ykprice":
		field, code, mo := ui.adminInput, ui.planCode, ui.priceMonths
		ui.adminInput = ""
		ui.planCode = ""
		ui.priceMonths = 0
		if mo <= 0 {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "admin.input_lost"))
			return
		}
		kind := "base"
		switch field {
		case "price":
			kind = "p2p"
		case "ykprice":
			kind = "yk"
		}
		err := a.setPlanPrice(ctx, code, mo, kind, text)
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		switch {
		case field == "baseprice":
			a.afterPlanPriceEdit(ctx, chatID, code, mo)
		case code != "":
			a.showPlanMonth(ctx, chatID, code, mo)
		case field == "price":
			a.showP2PAdmin(ctx, chatID)
		default:
			a.showYooKassaAdmin(ctx, chatID)
		}
	case "starprice":
		mo := ui.priceMonths
		code := ui.planCode
		ui.adminInput = ""
		ui.priceMonths = 0
		ui.planCode = ""
		if mo <= 0 {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "admin.input_lost"))
			return
		}
		// Строгий разбор: раньше «100 ⭐» молча превращалось в 0 и стирало цену.
		v, ok := parseStars(text)
		if !ok {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendPayKB(ctx, chatID, i18n.T(lang, "stars.bad_price", text),
				[][]models.InlineKeyboardButton{navBack(lang, "menu:stars")})
			return
		}
		err := a.setPlanStars(ctx, code, mo, v)
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		if code != "" {
			a.showPlanMonth(ctx, chatID, code, mo)
			return
		}
		a.showStarsAdmin(ctx, chatID)
	case "currency":
		code := ui.planCode
		ui.adminInput = ""
		ui.planCode = ""
		err := a.setPlanCurrency(ctx, code, text)
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.afterPlanPriceEdit(ctx, chatID, code, 0)
	case "p2p_cur":
		ui.adminInput = ""
		v := strings.TrimSpace(text)
		if v == "-" {
			v = ""
		}
		if !validCurrencyInput(v) {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "plans.currency_invalid"))
			return
		}
		err := a.editP2PSettings(ctx, func(cfg *model.P2PConfig) { cfg.Currency = v })
		if a.telegramGatewaySaved(ctx, chatID, err) {
			a.showP2PAdmin(ctx, chatID)
		}
	case "yk_shop", "yk_secret", "yk_return", "yk_cur":
		field := ui.adminInput
		ui.adminInput = ""
		v := strings.TrimSpace(text)
		var update model.AdminGatewayUpdate
		switch field {
		case "yk_shop":
			update.Identifier = &v
		case "yk_secret":
			update.Secret = &v
		case "yk_return":
			if v != "" && !validGatewayReturnURL(v) {
				setTelegramAuditStatus(ctx, telegramAuditFailed)
				a.sendHome(ctx, chatID, i18n.T(lang, "pay.return_url_bad"))
				return
			}
			update.ReturnURL = &v
		case "yk_cur":
			if v == "-" {
				v = ""
			}
			if !validCurrencyInput(v) {
				setTelegramAuditStatus(ctx, telegramAuditFailed)
				a.sendHome(ctx, chatID, i18n.T(lang, "plans.currency_invalid"))
				return
			}
			update.Currency = &v
		}
		if a.telegramGatewaySaved(ctx, chatID, a.AdminWebSetGateway(ctx, model.PayMethodYooKassa, update)) {
			a.showYooKassaAdmin(ctx, chatID)
		}
	case "yk_autodays":
		ui.adminInput = ""
		d, _ := strconv.Atoi(strings.TrimSpace(text))
		err := a.editGatewayConfig(ctx, model.PayMethodYooKassa, func(cfg *model.BotConfig) {
			cfg.YooKassa.AutoPayDays = d
			cfg.NormalizeYooKassa()
		})
		if a.telegramGatewaySaved(ctx, chatID, err) {
			a.showYooKassaAdmin(ctx, chatID)
		}
	case "inv_days":
		ui.adminInput = ""
		a.createInviteDays(ctx, chatID, text)
	case "inv_uses":
		ui.adminInput = ""
		a.createInviteUses(ctx, chatID, text)
	case "subdomain":
		a.setSubdomain(ctx, chatID, text)
	case "wh_addr":
		// Принимаем и голый порт («18080»), и полный адрес («:18080»,
		// «0.0.0.0:18080»). Мусор больше не сохраняем: раньше он проходил
		// молча, экран показывал 8080 (значение по умолчанию при разборе), на
		// 8080 же переписывался compose — а веб-сервер после перезапуска
		// пытался слушать несуществующий порт, падал, и вебхуки всех платёжек
		// переставали приходить. Админ при этом видел «сохранено».
		addr, ok := normalizeListenAddr(text)
		ui.adminInput = ""
		if !ok {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "wh.port_bad"))
			return
		}
		if err := a.startWebhookPortChange(ctx, addr, "telegram"); err != nil {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, saveFailNote(lang, err))
			return
		}
		setTelegramAuditStatus(ctx, telegramAuditAccepted)
	case "wh_base":
		text = normalizeBaseURL(text)
		ui.adminInput = ""
		if !validBaseURL(text) {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "wh.base_bad"))
			return
		}
		a.saveWebhookSetting(ctx, chatID, func(w *model.WebhookConfig) { w.PublicBaseURL = text })
	case "wh_secret":
		ui.adminInput = ""
		a.saveWebhookSetting(ctx, chatID, func(w *model.WebhookConfig) { w.RemnawaveSecret = strings.TrimSpace(text) })
	case "cb_token", "cb_asset":
		field := ui.adminInput
		ui.adminInput = ""
		var update model.AdminGatewayUpdate
		if field == "cb_token" {
			update.Secret = &text
		} else {
			update.Asset = &text
		}
		if a.telegramGatewaySaved(ctx, chatID, a.AdminWebSetGateway(ctx, model.PayMethodCryptoBot, update)) {
			a.showCryptoBotAdmin(ctx, chatID)
		}
	case "ctc_group":
		a.setContact(ctx, chatID, "group", text)
	case "ctc_support":
		a.setContact(ctx, chatID, "support", text)
	case "mbt_new_text", "mbt_new_url", "mbt_text", "mbt_url":
		a.applyMenuButtonInput(ctx, chatID, ui.adminInput, text)
	case "leg_terms_text":
		a.setLegalDoc(ctx, chatID, model.LegalTerms, "text", text)
	case "leg_terms_url":
		a.setLegalDoc(ctx, chatID, model.LegalTerms, "url", text)
	case "leg_privacy_text":
		a.setLegalDoc(ctx, chatID, model.LegalPrivacy, "text", text)
	case "leg_privacy_url":
		a.setLegalDoc(ctx, chatID, model.LegalPrivacy, "url", text)
	case "traffic_gb":
		mo := ui.priceMonths
		code := ui.planCode
		ui.adminInput = ""
		ui.priceMonths = 0
		ui.planCode = ""
		var err error
		if v := strings.TrimSpace(text); v == "-" {
			err = a.inheritPlanTraffic(ctx, code, mo)
		} else {
			gb, _ := strconv.Atoi(v)
			err = a.setPlanTraffic(ctx, code, mo, gb)
		}
		if err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.afterPlanPriceEdit(ctx, chatID, code, mo)
	case "plan_traffic_gb":
		code := ui.planCode
		ui.adminInput = ""
		ui.planCode = ""
		gb, ok := parseGBOrZero(text)
		if !ok {
			lang := a.lang(chatID)
			a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.plan_gb_invalid"),
				[][]models.InlineKeyboardButton{navBack(lang, "pln:str:"+code)})
			return
		}
		if err := a.setPlanTrafficGB(ctx, code, gb); err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.showPlanStrategy(ctx, chatID, code)
	case "device_limit":
		code := ui.planCode
		ui.adminInput = ""
		ui.priceMonths = 0
		ui.planCode = ""
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		if err := a.setPlanDeviceLimit(ctx, code, n); err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.afterPlanPriceEdit(ctx, chatID, code, 0)
	case "bcast":
		ui.adminInput = ""
		a.previewBroadcast(ctx, chatID, text)
	case "promo_create":
		ui.adminInput = ""
		a.createPromoFromText(ctx, chatID, text)
	case "mn_login", "mn_pass", "mn_name":
		field := ui.adminInput
		ui.adminInput = ""
		a.setMoyNalogField(ctx, chatID, field, text)
	case "pl_merchant", "pl_secret", "pl_return":
		field := ui.adminInput
		ui.adminInput = ""
		a.setPlategaField(ctx, chatID, field, text)
	case "ym_receiver", "ym_secret", "ym_client", "ym_csecret", "ym_token", "ym_return":
		field := ui.adminInput
		ui.adminInput = ""
		a.setYooMoneyField(ctx, chatID, field, text)
	case "hl_merchant", "hl_key", "hl_tocur", "hl_subtract", "hl_lifetime", "hl_return":
		field := ui.adminInput
		ui.adminInput = ""
		a.setHeleketField(ctx, chatID, field, text)
	case "trb_key", "trb_url":
		field := ui.adminInput
		ui.adminInput = ""
		a.setTributeField(ctx, chatID, field, text)
	case "trb_plid", "trb_plurl":
		field, code := ui.adminInput, ui.planCode
		ui.adminInput = ""
		ui.planCode = ""
		a.setTributeLinkField(ctx, chatID, code, field, text)
	case "panel_apikey", "panel_cookie":
		field := ui.adminInput
		ui.adminInput = ""
		a.setPanelSecret(ctx, chatID, field, text)
	case "panel_url", "panel_token":
		field := ui.adminInput
		ui.adminInput = ""
		a.setPanelConn(ctx, chatID, field, text)
	case "paylog":
		ui.adminInput = ""
		a.adminSendPayLog(ctx, chatID, text)
	case "link_panel":
		uid := ui.linkUID
		ui.adminInput = ""
		ui.linkUID = 0
		a.adminLinkPanel(ctx, chatID, uid, text)
	case "grant_days":
		a.applyGrantDays(ctx, chatID, text)
	case "pay_user":
		a.applyPayUserSearch(ctx, chatID, text)
	case "user_find":
		a.applyUserSearch(ctx, chatID, text)
	case "wl_add":
		ui.adminInput = ""
		added, skipped, err := a.addWhitelistIDs(ctx, text)
		switch {
		case added > 0 && (skipped > 0 || err != nil):
			setTelegramAuditStatus(ctx, telegramAuditPartial)
			a.noticeThen(ctx, chatID, i18n.T(lang, "wl.change_partial"), func() { a.showWhitelist(ctx, chatID, 0) })
		case err != nil:
			setTelegramAuditError(ctx, err)
			a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		case added == 0:
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "wl.ask_ids"))
		default:
			setTelegramAuditStatus(ctx, telegramAuditOK)
			a.showWhitelist(ctx, chatID, 0)
		}
	case "wh_domain":
		ui.adminInput = ""
		d := cleanDomain(text)
		if d == "" {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "wh.domain_bad"))
			return
		}
		a.saveWebhookSetting(ctx, chatID, func(w *model.WebhookConfig) {
			w.Domain, w.PublicBaseURL = d, "https://"+d
		})
	case "ref_value", "ref_invitee_value", "ref_percent":
		field := ui.adminInput
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.askInput(ctx, chatID, i18n.T(lang, "admin.invalid_integer"), "menu:refadmin")
			return
		}
		ui.adminInput = ""
		n = max(n, 0)
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.NormalizeReferral()
			switch field {
			case "ref_value":
				a.botCfg.Referral.BonusValue = n
			case "ref_invitee_value":
				a.botCfg.Referral.InviteeValue = n
				if n > 0 && a.botCfg.Referral.InviteeKind == "" {
					a.botCfg.Referral.InviteeKind = model.ReferralBonusBalance
				}
			case "ref_percent":
				a.botCfg.Referral.Percent = min(n, 100)
			}
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showReferralAdmin(ctx, chatID)
	case "cab_path":
		ui.adminInput = ""
		a.setCabinetPath(ctx, chatID, text)
	case "cab_title":
		ui.adminInput = ""
		a.setCabinetField(ctx, chatID, "title", text)
	case "cab_desc":
		ui.adminInput = ""
		a.setCabinetField(ctx, chatID, "desc", text)
	case "cab_favicon":
		ui.adminInput = ""
		a.setCabinetField(ctx, chatID, "favicon", text)
	case "cab_chat":
		ui.adminInput = ""
		a.setCabinetChat(ctx, chatID, text)
	case "wui_name", "wui_accent", "wui_logourl", "wui_logodurl":
		field := strings.TrimPrefix(ui.adminInput, "wui_")
		ui.adminInput = ""
		a.setWebUIText(ctx, chatID, field, text)
	case "mail_from", "mail_fromname", "mail_host", "mail_user", "mail_pass", "mail_apiurl", "mail_apikey":
		field := strings.TrimPrefix(ui.adminInput, "mail_")
		ui.adminInput = ""
		a.setMailField(ctx, chatID, field, text)
	case "device_per":
		mo := ui.priceMonths
		code := ui.planCode
		ui.adminInput = ""
		ui.priceMonths = 0
		ui.planCode = ""
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		if err := a.setPlanDevices(ctx, code, mo, n); err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.afterPlanPriceEdit(ctx, chatID, code, mo)
	case "ntf_trial_days":
		ui.adminInput = ""
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		if n < 0 {
			n = 0
		}
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.Reminders.TrialDaysBefore = n
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showNotifyAdmin(ctx, chatID)
	case "trial_days":
		ui.adminInput = ""
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		a.setTrialDays(n)
		_ = a.saveBotConfig(ctx)
		a.showTrialAdmin(ctx, chatID)
	case "trial_gb":
		ui.adminInput = ""
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		a.setTrialGB(n)
		_ = a.saveBotConfig(ctx)
		a.showTrialAdmin(ctx, chatID)
	case "trial_reset_pct", "trial_reset_max":
		field := ui.adminInput
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.askInput(ctx, chatID, i18n.T(lang, "admin.invalid_integer"), "trial:rules")
			return
		}
		ui.adminInput = ""
		if field == "trial_reset_pct" {
			a.setTrialResetPct(n)
		} else {
			a.setTrialResetMax(n)
		}
		_ = a.saveBotConfig(ctx)
		a.showTrialRules(ctx, chatID)
	case "addsub_gb":
		ui.adminInput = ""
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		if n < 0 {
			n = 0
		}
		if n > addSubMaxGB {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendPayKB(ctx, chatID, i18n.T(a.lang(chatID), "addsub.bad_gb", addSubMaxGB),
				[][]models.InlineKeyboardButton{navBack(a.lang(chatID), "menu:addsub")})
			return
		}
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.AddSub.TrafficGB = n
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showAddSubAdmin(ctx, chatID)
	case "addsub_name", "addsub_desc":
		field := ui.adminInput
		ui.adminInput = ""
		v := strings.TrimSpace(text)
		if field == "addsub_name" {
			v = firstLine(v)
		}
		if limit := planFieldLimit("plan_" + field); len([]rune(v)) > limit {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.too_long", limit),
				[][]models.InlineKeyboardButton{navBack(lang, "menu:addsub")})
			return
		}
		a.mu.Lock()
		if a.botCfg != nil {
			// Прочерк стирает (возврат к стандартному тексту), пустой ввод не
			// трогает — как в полях тарифа.
			switch {
			case v == "-" && field == "addsub_name":
				a.botCfg.AddSub.Name = ""
			case v == "-":
				a.botCfg.AddSub.Description = ""
			case v == "":
			case field == "addsub_name":
				a.botCfg.AddSub.Name = v
			default:
				a.botCfg.AddSub.Description = v
			}
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showAddSubAdmin(ctx, chatID)
	case "trial_hwid":
		ui.adminInput = ""
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		a.setTrialHWID(n)
		_ = a.saveBotConfig(ctx)
		a.showTrialAdmin(ctx, chatID)
	case "trial_q_days":
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		ui.trialQuick.days = max(0, n)
		ui.adminInput = "trial_q_gb"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "trial.q_gb"), "menu:trial")
	case "trial_q_gb":
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		ui.trialQuick.trafficGB = max(0, n)
		ui.adminInput = "trial_q_hwid"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "trial.q_hwid"), "menu:trial")
	case "plan_q_price":
		mo := ui.priceMonths
		if mo <= 0 {
			ui.adminInput = ""
			ui.priceMonths = 0
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(lang, "admin.input_lost"))
			return
		}
		err := a.setPlanPrice(ctx, "", mo, "base", text)
		setTelegramAuditError(ctx, err)
		if err != nil {
			ui.adminInput = ""
			ui.priceMonths = 0
			a.planInputFailed(ctx, chatID, err)
			return
		}
		ui.adminInput = "plan_q_traffic"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "pricing.q_traffic", mo), "menu:pricing")
	case "plan_q_traffic":
		mo := ui.priceMonths
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		if err := a.setPlanTraffic(ctx, "", mo, n); err != nil {
			ui.adminInput = ""
			ui.priceMonths = 0
			a.planInputFailed(ctx, chatID, err)
			return
		}
		ui.adminInput = "plan_q_hwid"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "pricing.q_hwid", mo), "menu:pricing")
	case "plan_q_hwid":
		mo := ui.priceMonths
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		ui.adminInput = ""
		ui.priceMonths = 0
		if err := a.setPlanDevices(ctx, "", mo, n); err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.showPlanSquads(ctx, chatID, mo)
	case "torrent_strike":
		a.setTorrentStrikeLimit(ctx, chatID, text)
	case "trial_q_hwid":
		n, _ := strconv.Atoi(strings.TrimSpace(text))
		ui.adminInput = ""
		draft := ui.trialQuick
		ui.trialQuick = trialQuickDraft{}
		err := a.saveTrialQuick(ctx, draft.days, draft.trafficGB, max(0, n))
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.log.Warn("quick trial settings not saved", "err", err)
			a.noticeThen(ctx, chatID, i18n.T(lang, "err.storage"), func() { a.showTrialAdmin(ctx, chatID) })
			return
		}
		a.showTrialAdmin(ctx, chatID)
	default:
		// Отличить «админ просто написал боту» от «ожидание не пережило
		// перезапуск» здесь нечем: ожидание живёт в памяти процесса, и после
		// перезапуска adminInput пуст ровно так же. Поэтому один честный
		// текст на оба случая: раньше сообщение просто удалялось и человек не
		// получал НИЧЕГО — ни ошибки, ни подсказки.
		a.sendHome(ctx, chatID, i18n.T(lang, "admin.input_lost"))
	}
}

func (a *App) rejectP2PPaymentCore(ctx context.Context, id int64, text string) error {
	a.p2pAdminMu.Lock()
	defer a.p2pAdminMu.Unlock()
	if a.store == nil || id <= 0 || len(text) > 4096 {
		return errors.New("storage unavailable")
	}
	req, err := a.store.GetP2PRequest(ctx, id)
	if err != nil {
		return err
	}
	if req == nil || (req.Status != model.P2PAwaiting && req.Status != model.P2PSubmitted) {
		return errors.New("request unavailable")
	}
	req.Status = model.P2PRejected
	req.Comment = text
	req.DecidedAt = time.Now().UTC().Format(time.RFC3339)
	if err = a.store.UpdateP2PRequest(ctx, req); err != nil {
		return err
	}
	a.payLog(ctx, model.PayMethodP2P, p2pExt(req.ID), req.TelegramID, "rejected", "%s", text)
	rejected := &model.Payment{TelegramID: req.TelegramID, Method: model.PayMethodP2P, Months: req.Months, Amount: req.Price + curSuffix(a.curFor(model.PayMethodP2P)), Status: model.PaymentRejected, Comment: text}
	if req.Snapshot.IsTraffic() {
		rejected.Snapshot = req.Snapshot
	}
	paymentErr := a.store.AddPayment(ctx, rejected)
	a.cleanupP2PUser(ctx, req.TelegramID)
	if paymentErr == nil {
		a.removeP2PReceipt(req.ID)
	}
	if hasChat(req.TelegramID) {
		a.notify(ctx, req.TelegramID, i18n.T(a.lang(req.TelegramID), "p2p.user_paid_rejected", html.EscapeString(text)))
	}
	if paymentErr != nil {
		return errors.Join(model.ErrP2PDecisionPartial, paymentErr)
	}
	return nil
}

func curSuffix(cur string) string {
	if cur == "" {
		return ""
	}
	return " " + cur
}

const curRUB = "₽"

func p2pExt(id int64) string { return "p2p:" + strconv.FormatInt(id, 10) }

func (a *App) curFor(string) string { return curRUB }

func splitTrim(s, sep string) []string {
	var out []string
	for _, p := range strings.Split(s, sep) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (a *App) formatFiatPrices(method string) string {
	pr := a.pricing()
	var parts []string
	for _, mo := range model.PlanMonths {
		if v := pr.Fiat(method, mo); v != "" {
			parts = append(parts, strconv.Itoa(mo)+"м="+v)
		}
	}
	if len(parts) == 0 {
		return "—"
	}
	return strings.Join(parts, " ")
}

func (a *App) cleanupP2PUser(ctx context.Context, userChatID int64) {
	a.mu.Lock()
	ui, ok := a.ui[userChatID]
	a.mu.Unlock()
	if !ok || ui == nil {
		return
	}
	if ui.p2pShotMsgID != 0 {
		a.msg.Delete(ctx, userChatID, ui.p2pShotMsgID)
		ui.p2pShotMsgID = 0
	}
	if ui.p2pSubmitMsgID != 0 {
		a.msg.Delete(ctx, userChatID, ui.p2pSubmitMsgID)
		ui.p2pSubmitMsgID = 0
	}
}
