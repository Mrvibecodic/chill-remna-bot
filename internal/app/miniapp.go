package app

import (
	"context"
	"slices"
	"strings"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/web"
)

// This file implements web.MiniProvider: thin, read-mostly adapters that expose
// the bot's EXISTING data/predicates to the Mini App API. No business logic is
// duplicated here — every value mirrors what the chat bot already computes, so
// the Mini App can never offer an action the bot doesn't have.

// MiniEnabled reports the Mini App feature flag.
func (a *App) MiniEnabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.botCfg != nil && a.botCfg.MiniApp.Enabled
}

// MiniBotToken returns the Telegram bot token (used for init-data validation).
func (a *App) MiniBotToken() string { return a.cfg.BotToken }

// MiniMe returns the user's basic profile (balance, language).
func (a *App) MiniMe(ctx context.Context, tgID int64) web.MiniMeDTO {
	dto := web.MiniMeDTO{TgID: tgID, Lang: a.lang(tgID)}
	if a.store != nil {
		if u, _ := a.store.GetUser(ctx, tgID); u != nil {
			dto.BalanceK = u.Balance
			dto.Name = displayName(a.lang(tgID), u.FirstName, u.Username)
		}
		// Знак идентификатора больше не признак «аккаунт по почте»: после
		// привязки Telegram у аккаунта и положительный идентификатор, и почта.
		if wu, _ := a.store.GetWebUserByTgID(ctx, tgID); wu != nil {
			dto.Email = wu.Email
		}
	}
	return dto
}

// MiniMenu mirrors navRow: it reports exactly which actions the chat bot would
// offer this user, plus the enabled payment methods and contact links.
func (a *App) MiniMenu(ctx context.Context, tgID int64, web_ bool) web.MiniMenuDTO {
	dto := web.MiniMenuDTO{
		HasSub:         a.userHasSub(ctx, tgID),
		TrialAvailable: a.trialAvailable(ctx, tgID),
		ReferralOn:     a.referralCfg().Enabled,
		TopUpOn:        a.topUpOpen(web_),
		SupportURL:     a.supportURL(),
	}
	if dto.HasSub {
		dto.CanRenew = a.renewEligible(ctx, tgID)
		dto.TrafficOwner = a.trafficOwner(ctx, tgID) != nil
	}
	// Кому триал не выдаётся (см. handleMiniTrial), тому и не предлагается.
	if dto.TrialAvailable && !a.CabinetTrialAllowed(ctx, tgID) {
		dto.TrialAvailable = false
	}
	dto.OwnPlan, dto.RenewNote, dto.RenewGone = a.ownPlanView(ctx, tgID, a.lang(tgID))
	dto.Legal = a.miniLegalDocs(tgID)
	if len(dto.Legal) > 0 {
		cfgLegal := a.legalCfg()
		dto.LegalOnPay = cfgLegal.OnPay
		dto.LegalInMenu = cfgLegal.InMenu
		dto.LegalGateStart = cfgLegal.GateStart
		dto.LegalAccept = a.legalRequired(ctx, tgID)
	}
	a.mu.Lock()
	if a.botCfg != nil {
		c := a.botCfg
		dto.GroupURL = c.Contact.GroupURL
		if c.Stars.Enabled && !web_ {
			dto.PayMethods = append(dto.PayMethods, model.PayMethodStars)
		}
		if c.YooKassa.Enabled {
			dto.PayMethods = append(dto.PayMethods, model.PayMethodYooKassa)
		}
		if _, ok := cbFiat(c.Pricing.Currency); c.CryptoBot.Enabled && ok {
			dto.PayMethods = append(dto.PayMethods, model.PayMethodCryptoBot)
		}
		// Platega выставляет счёт только в рублях (см. plGridCurrencyOK):
		// при нерублёвой сетке способ не показываем, а не показываем и продаём
		// по курсу один к одному.
		if c.Platega.Enabled && a.plGridCurrencyOKLocked() {
			dto.PayMethods = append(dto.PayMethods, model.PayMethodPlatega)
		}
		// ЮMoney — тоже только рубли, и покупателя ведём на страницу бота:
		// без публичного адреса способа нет.
		if c.YooMoney.Enabled && c.YooMoney.Ready() && a.publicBaseURLLocked() != "" && a.plGridCurrencyOKLocked() {
			dto.PayMethods = append(dto.PayMethods, model.PayMethodYooMoney)
		}
		if c.Heleket.Enabled {
			dto.PayMethods = append(dto.PayMethods, model.PayMethodHeleket)
		}
		// Tribute выдаёт подписку по Telegram покупателя: аккаунту сайта без
		// Telegram кнопка вела бы в отказ.
		if c.Tribute.Enabled && !(web_ && tgID <= 0) {
			dto.PayMethods = append(dto.PayMethods, model.PayMethodTribute)
		}
		if c.P2P.Enabled {
			dto.PayMethods = append(dto.PayMethods, model.PayMethodP2P)
		}
		// Способы, снятые с этого места в «Доступности».
		dto.PayMethods = slices.DeleteFunc(dto.PayMethods, func(m string) bool {
			return !payAccessLocked(c, m, web_)
		})
	}
	a.mu.Unlock()
	// Названия и описания способов — те же, что в чате (правятся в «Тексты
	// бота»); страница без них показывает свои встроенные.
	dto.PayLabels, dto.PayNotes = payMethodWebTexts(a.lang(tgID))
	return dto
}

// MiniSubscription mirrors showMySubs: link, expiry, status, and the read-only
// devices count (only the connected number is sent when no per-user limit).
func (a *App) MiniSubscription(ctx context.Context, tgID int64) web.MiniSubDTO {
	// Как в чате: один поиск человека в панели на весь экран.
	ctx = remnawave.WithLookupMemo(ctx)
	panel := a.panelClient()
	var dto web.MiniSubDTO
	if panel == nil {
		return dto
	}
	snap, ok, _ := panel.SubscriptionSnapshot(ctx, tgID)
	if !ok {
		return dto
	}
	url, expireAt := snap.URL, snap.ExpireAt
	dto.Active = true
	dto.Status = snap.Status
	dto.SubURL = a.rewriteSub(url)
	dto.TrafficOK = true
	dto.TrafficUsed = snap.TrafficUsed
	dto.TrafficLimit = snap.TrafficLimit
	if !snap.NextReset.IsZero() {
		dto.TrafficResetTS = snap.NextReset.Unix()
	}
	dto.ExpireAt = formatExpire(expireAt, a.lang(tgID))
	// Тариф — только у живой подписки, как в чате: у истёкшей, исчерпанной
	// и заблокированной там отдельный экран без него.
	if !strings.EqualFold(snap.Status, remnawave.StatusDisabled) && subDeadKey(snap.Status, expireAt) == "" {
		dto.PlanTitle = a.clientPlanTitle(ctx, a.lang(tgID), tgID)
		if dto.Geo = a.geoShown(ctx); dto.Geo {
			dto.GeoLabel, dto.GeoIcon = geoWebButton(a.geoWebLang(tgID))
		}
	}
	if remnawave.IsEternal(expireAt) {
		dto.Eternal = true
	} else if t, err := time.Parse(time.RFC3339, expireAt); err == nil {
		dto.ExpireTS = t.Unix()
	}
	if info, dok := panel.DevicesByTelegramID(ctx, tgID); dok {
		info = a.withHwidDefault(ctx, info)
		dto.DevicesOK = true
		dto.DevicesUsed = info.Used
		dto.DeviceLimit = info.Limit
		dto.HasLimit = info.HasLimit
		// Тот же набор полей, что и в чате: экран один и тот же, решение о
		// показе — одно и то же, принято владельцем бота в админке.
		if cfg := a.devicesConfig(); cfg.Show() {
			lang := a.lang(tgID)
			for _, d := range info.List {
				name, meta := deviceParts(lang, d, cfg)
				dto.Devices = append(dto.Devices, web.MiniDeviceDTO{Name: name, Meta: meta})
			}
		}
	}
	// Same add-on state the chat screen shows, so the mini-app and the cabinet
	// don't hide a доп-сервер that ran out of traffic.
	if add, aok := a.addSubStatus(ctx, tgID); aok {
		dto.AddSubOK = true
		dto.AddSubUsed = add.Used
		dto.AddSubLimit = add.Limit
		dto.AddSubExhausted = add.Exhausted
		dto.AddSubOff = strings.EqualFold(add.Status, remnawave.StatusDisabled)
		// Название опции — тарифа пользователя (или общее).
		dto.AddSubName = a.userAddSubName(ctx, tgID)
	}
	return dto
}

// MiniPlans mirrors the chat storefront (showPlans): тарифы, доступные этому
// покупателю, каждый со своими сроками и условиями.
func (a *App) MiniPlans(ctx context.Context, tgID int64) web.MiniPlansDTO {
	var dto web.MiniPlansDTO
	// Гейт триала — тот же, что в чате: пока триал идёт, витрина закрыта,
	// чтобы его дни не сгорали (админ может разрешить покупку тумблером).
	if expireAt, locked := a.trialBuyLock(ctx, tgID); locked {
		lang := a.lang(tgID)
		dto.Notice = stripHTMLTags(i18n.T(lang, "buy.trial_locked_plain", formatExpire(expireAt, lang)))
		return dto
	}
	// Первая точка гейта доступности — сама витрина: тарифы фильтруются по
	// покупателю, скрытые «по ссылке» не показываются.
	plans, _, err := a.storefrontPlans(ctx, tgID)
	if err != nil {
		a.log.Warn("мини-апп: тарифы не прочитаны", "err", err, "user", tgID)
		return dto
	}
	// Свой тариф в режиме «по ссылке» витрина прячет, но продлевать его
	// человек вправе — как из чата по кнопке «Продлить».
	pc := a.miniPlanCtx(ctx, tgID)
	if own := a.ownLinkPlan(ctx, pc.own); own != nil {
		plans = append(plans, *own)
	}
	for i := range plans {
		pd, ok := a.miniPlanDTO(ctx, tgID, &plans[i], pc)
		switch {
		case !ok:
		case plans[i].IsTraffic():
			dto.Traffic = append(dto.Traffic, pd)
		default:
			dto.Plans = append(dto.Plans, pd)
		}
	}
	return dto
}

// miniPlanCtxT — общее для всех тарифов витрины: считается один раз.
type miniPlanCtxT struct {
	lang string
	// geoLang — язык названий стран. Классический дизайн свёрстан только
	// по-русски, и английские названия в нём выбивались бы из текста.
	geoLang     string
	fallbackCur string
	oldSnap     *model.PlanSnapshot
	oldExpire   string
	own         string
	// hwid — лимит устройств по умолчанию из панели, для сроков без своего.
	hwid   remnawave.HwidDefaults
	hwidOK bool
}

func (a *App) miniPlanCtx(ctx context.Context, tgID int64) miniPlanCtxT {
	pc := miniPlanCtxT{lang: a.lang(tgID), fallbackCur: a.pricing().Currency}
	pc.geoLang = pc.lang
	if a.webUICfg().Design == model.WebDesignClassic {
		pc.geoLang = i18n.Fallback
	}
	// Снимок последней сделки и конец срока — один раз на витрину, а не на
	// каждый срок каждого тарифа: зачёт остатка считается чистой функцией.
	if a.store != nil {
		if u, _ := a.store.GetUser(ctx, tgID); u != nil {
			pc.oldSnap, pc.oldExpire = u.Snapshot, u.SubExpireAt
		}
	}
	pc.own = planCodeOf(pc.oldSnap)
	pc.hwid, pc.hwidOK = a.hwidDefaults(ctx)
	return pc
}

// miniPlanDTO — один тариф витрины со сроками и условиями. false — продавать
// у тарифа нечего.
func (a *App) miniPlanDTO(ctx context.Context, tgID int64, p *model.Plan, pc miniPlanCtxT) (web.MiniPlanDTO, bool) {
	if !p.KnownKind() || (p.IsTraffic() && !trafficPlanSells(p)) {
		return web.MiniPlanDTO{}, false
	}
	lang := pc.lang
	pd := web.MiniPlanDTO{
		Code:        p.Code,
		Name:        p.Name,
		Description: p.Description,
		Icon:        p.Icon,
		Strategy:    p.Strategy,
		Own:         pc.own != "" && pc.own == p.Code,
		Kind:        p.Kind,
	}
	if a.planAddSubOn(p) {
		pd.AddSubName, pd.AddSubDesc = a.addSubTexts(lang, p)
		// Строку, убранную в «Текстах бота», не показывают и мини-апп с ЛК —
		// как строку серверов.
		gb, g := a.addSubShown(ctx, p)
		if i18n.T(lang, "buy.addsub_traffic", "1") != "" {
			pd.AddSubTrafficGB = &gb
		}
		if i18n.T(lang, "buy.addsub_countries", 1, "1") != "" {
			for _, c := range g.countries {
				pd.AddSubCountries = append(pd.AddSubCountries, web.MiniCountryDTO{Flag: c.Flag, Code: c.Code, Name: c.label(pc.geoLang)})
			}
		}
	}
	if p.IsTraffic() {
		return a.miniTrafficTerms(ctx, tgID, p, pc, pd), true
	}
	// Аккаунту кабинета без Telegram Tribute не выдаст подписку: её
	// получатель — telegram_user_id покупателя.
	if tgID > 0 {
		url, terms := a.tributeOffer(lang, p, p.Code)
		pd.Tribute = url != ""
		if len(terms) > 0 {
			pd.TributeHint = stripHTMLTags(i18n.T(lang, "trb.pay_terms", strings.Join(terms, ", ")))
		}
	}
	cur := planCurrencyOr(p, pc.fallbackCur)
	// Лучшая цена за месяц — подсветка «выгодного» (раньше фронт жёстко
	// подсвечивал третью из четырёх позиций).
	bestIdx, bestRate := -1, int64(0)
	// Строку серверов админ может убрать в «Текстах бота» — тогда её нет и здесь.
	showServers := i18n.T(lang, "buy.servers", "1") != ""
	showTerm := i18n.T(lang, "buy.traffic_terms", "1") != ""
	for j := range p.Durations {
		d := &p.Durations[j]
		if d.Months <= 0 || d.Base == "" {
			continue
		}
		// squadGeo ходит в панель (кэш) и сам берёт a.mu.
		g := a.squadGeo(ctx, p.IntSquadsFor(d))
		dv := planDevShown(p, d, pc.hwid, pc.hwidOK)
		gb := p.TrafficGBFor(d)
		var countries []web.MiniCountryDTO
		for _, c := range g.countries {
			countries = append(countries, web.MiniCountryDTO{Flag: c.Flag, Code: c.Code, Name: c.label(pc.geoLang)})
		}
		pd.Durations = append(pd.Durations, web.MiniDurationDTO{
			Months:       d.Months,
			Price:        d.Base,
			Currency:     cur,
			TrafficGB:    gb,
			Devices:      dv.n,
			DevicesUnlim: dv.unlim,
			Countries:    countries,
			Discount:     discountLabel(lang, p, d),
			// Зачёт остатка при смене тарифа — та же математика, что
			// применит финализация (см. plans_switch.go).
			SwitchDays: switchCredit(pc.oldSnap, pc.oldExpire, a.planSnapshotOf(p, d, d.Months)),
		})
		last := &pd.Durations[len(pd.Durations)-1]
		if showServers {
			last.Servers = g.hosts
		}
		last.Works = a.geoPlanServices(ctx, pc.geoLang, p.IntSquadsFor(d))
		if gb > 0 {
			last.TrafficText = trafficValue(lang, p.Strategy, gb)
			if n, _ := model.TrafficPeriods(p.Strategy, d.Months); showTerm && n > 1 && p.Strategy != "NO_RESET" {
				last.TrafficTerm = termTotal(lang, p.Strategy, d.Months, gb)
			}
		}
		if k, ok := rubToKopecks(d.Base); ok && k > 0 {
			rate := k / int64(d.Months)
			if bestIdx < 0 || rate < bestRate {
				bestIdx, bestRate = len(pd.Durations)-1, rate
			}
		}
	}
	if bestIdx >= 0 && len(pd.Durations) > 1 {
		pd.Durations[bestIdx].Preferred = true
		pd.Durations[bestIdx].Best = !a.webUICfg().HideBest
	}
	return pd, len(pd.Durations) > 0
}

// MiniTrial activates the free trial (mirrors activateTrial's core). Read of
// availability uses the same predicate as the chat bot.
func (a *App) MiniTrial(ctx context.Context, tgID int64) web.MiniActionDTO {
	// Как activateTrial в чате: сначала найти аккаунт, заведённый в панели
	// раньше бота, — у такого человека триала быть не должно.
	a.syncPanelAccount(ctx, tgID)
	link, expireAt, ok, err := a.trialOnce(ctx, tgID)
	if !ok {
		if expireAt != "" {
			lang := a.lang(tgID)
			return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "mini.trial_found_sub", formatExpire(expireAt, lang)))}
		}
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.trial_unavailable"))}
	}
	if err != nil {
		return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "мини-апп", err))}
	}
	return web.MiniActionDTO{OK: true, SubURL: link, ExpireAt: formatExpire(expireAt, a.lang(tgID))}
}

// miniSale разрешает пару «тариф + срок» из запроса мини-аппа/кабинета в
// продажу. nil — продавать нечего: неизвестный код, срок снят с продажи,
// тариф выключен или закрыт этому покупателю. Правила зеркалят чат: витрина
// такого не предлагает, значит и счёт по прямому запросу не создаётся.
func (a *App) miniSale(ctx context.Context, tgID int64, code string, months int, pack string) *sale {
	if code == "" || code == model.PlanCodeBase {
		// Пустой код — старый фронт из кэша: он знает только «Базовый».
		// Тот же признак, что у витрины: срок без базовой цены снят с продажи.
		if pack != "" || !a.periodOnSale(months) {
			return nil
		}
		// Гейт здесь — baseSaleAllowed: «Базовый» в режиме «по ссылке»
		// продаётся только тому, кто открыл его ссылку или продлевает свой.
		if !a.baseSaleAllowed(ctx, tgID) && !a.baseLinkSale(ctx, tgID) {
			return nil
		}
		return baseSale(months)
	}
	p, err := a.planByCode(ctx, code)
	if err != nil || p == nil {
		return nil
	}
	if p.IsTraffic() {
		return a.miniTrafficSale(ctx, tgID, p, months, pack)
	}
	if !p.Enabled || pack != "" || !p.KnownKind() {
		return nil
	}
	// «По ссылке» продаётся только тому, кто открыл ссылку тарифа (в чате или
	// в мини-аппе — MiniPlanLink) или продлевает свой: API не должен
	// становиться обходом скрытности.
	if model.NormalizeAvailability(p.Availability) == model.PlanAvailLink && !a.linkSaleAllowed(ctx, tgID, p.Code) {
		return nil
	}
	if !a.planAccessibleFor(ctx, p, tgID) {
		return nil
	}
	d := p.Duration(months)
	if d == nil || d.Base == "" {
		return nil
	}
	return &sale{Plan: p, D: d, Months: months}
}

// SessionVersion — текущее поколение пропусков кабинета и мини-аппа.
func (a *App) SessionVersion() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return 0
	}
	return a.botCfg.Cabinet.SessionVer
}

// MiniLegalRequired — нужно ли принять документы перед действием. Единый гейт
// для всех ручек мини-аппа и кабинета: точечные проверки внутри отдельных
// действий оставлены как защита в глубину, но новое действие теперь закрыто
// само собой.
func (a *App) MiniLegalRequired(ctx context.Context, tgID int64) bool {
	return a.legalRequired(ctx, tgID)
}

// MiniCheckout buys/renews a plan duration. Only the "balance" method
// completes in-app (reuses finalizePurchase, the same provisioning core as
// the chat flow); other methods return a payment URL or Redirect=true.
func (a *App) MiniCheckout(ctx context.Context, tgID int64, plan string, months int, pack, method string, shownPrice string, web_, p2pInApp bool) web.MiniActionDTO {
	if expireAt, locked := a.trialBuyLock(ctx, tgID); locked {
		lang := a.lang(tgID)
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "buy.trial_locked_plain", formatExpire(expireAt, lang)))}
	}
	// Вторая точка гейта доступности: создание счёта. Без неё авторизованный
	// пользователь покупал бы тариф, недоступный ему по режиму, прямым
	// запросом мимо витрины.
	s := a.miniSale(ctx, tgID, plan, months, pack)
	if s == nil {
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.plan_unavailable"))}
	}
	// Гейт документов — до выбора способа: оплата с баланса и P2P идут мимо
	// miniPayURLCore, и проверка только там оставляла их без согласия.
	if a.legalRequired(ctx, tgID) {
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.legal_first"))}
	}
	// Способ, снятый с этого места в «Доступности»: страница могла открыться
	// до снятия галочки. Новый счёт не выставляется.
	if method != model.PayMethodBalance && !a.payShown(method, web_) {
		a.payLog(ctx, method, "", tgID, "checkout_error", "источник=%s: способ скрыт в «Доступности»", miniSource(web_))
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.pay_method"))}
	}
	// Сверка показанной цены с сегодняшней — до всех способов. Список тарифов
	// фронт кэширует до перезагрузки страницы, поэтому здесь окно расхождения
	// шире, чем в чате: не секунды, а часы. Молча выставлять другую сумму
	// нельзя; фронт по этой ошибке перечитывает тарифы.
	// Tribute списывает свою цену, а не цену бота, — сверять нечего.
	if now := a.saleBase(s); method != model.PayMethodTribute && priceMoved(shownPrice, now) {
		cur := curSuffix(curSymbol(a.pricing().Currency))
		a.payLog(ctx, "", "", tgID, "price_changed", "было %s стало %s plan=%s months=%d",
			shownPrice, now, s.planCode(), s.Months)
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "buy.price_changed", shownPrice+cur, now+cur))}
	}
	if method == model.PayMethodP2P {
		// Реквизиты на странице — кабинету всегда, мини-аппу, если фронт
		// умеет принять чек на месте. Допуск тот же, что в чате (MiniP2PWeb).
		if web_ || p2pInApp {
			return a.MiniP2PWeb(ctx, tgID, s)
		}
		return a.MiniP2P(ctx, tgID, s)
	}
	if method != model.PayMethodBalance {
		payURL, invoice, err := a.miniPayURL(ctx, tgID, s, method, web_)
		if err != nil {
			return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "мини-апп", err))}
		}
		return web.MiniActionDTO{OK: true, PayURL: payURL, Invoice: invoice}
	}

	// Намерения покупки здесь нет (счёт из мини-аппа намеренно не перебивает
	// выбор в чате), поэтому сделки различает конец срока ДО покупки.
	if a.store == nil {
		return web.MiniActionDTO{Error: "хранилище недоступно"}
	}
	res := a.payBalance(ctx, tgID, s, true, a.miniBalanceDiscr(ctx, tgID, s))
	lang := a.lang(tgID)
	switch res.kind {
	case balIssued:
		out := web.MiniActionDTO{OK: true, Done: true, SubURL: res.link, ExpireAt: formatExpire(res.expireAt, lang)}
		if s.Pack != nil {
			out.Message = stripHTMLTags(i18n.T(lang, "mini.pack_done", s.Pack.GB))
		}
		return out
	case balRefunded:
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "mini.pack_refunded"))}
	case balNoStore:
		return web.MiniActionDTO{Error: "хранилище недоступно"}
	case balJustBought:
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "buy.just_bought"))}
	case balAlready:
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "mini.already_bought"))}
	case balNoFunds:
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "mini.no_funds"))}
	case balDeductFailed, balFailed:
		return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "мини-апп", res.err))}
	}
	return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "mini.plan_unavailable"))}
}

// buyCooldown — сколько после выдачи повтор той же покупки считается двойным
// нажатием. Полминуты: за это время человек не успевает осознанно захотеть
// второй такой же период, а палец по кнопке попадает дважды легко.
const buyCooldown = 30 * time.Second

func (a *App) boughtJustNow(key string) bool {
	a.thrMu.Lock()
	defer a.thrMu.Unlock()
	t, ok := a.recentBuy[key]
	return ok && time.Since(t) <= buyCooldown
}

func (a *App) markBought(key string) {
	now := time.Now()
	a.thrMu.Lock()
	defer a.thrMu.Unlock()
	if a.recentBuy == nil {
		a.recentBuy = map[string]time.Time{}
	}
	for k, t := range a.recentBuy {
		if now.Sub(t) > buyCooldown {
			delete(a.recentBuy, k)
		}
	}
	a.recentBuy[key] = now
}

// miniLegalDocs — документы сервиса для мини-аппа и кабинета: тот же состав,
// что показывает чат-бот, но текст приведён к безопасной разметке (страницу
// рисует браузер, а текст задаёт админ).
func (a *App) miniLegalDocs(tgID int64) []web.MiniLegalDTO {
	lang := a.lang(tgID)
	var out []web.MiniLegalDTO
	for _, it := range a.legalCfg().Docs() {
		d := web.MiniLegalDTO{Kind: it.Kind, Title: legalDocTitle(lang, it.Kind), URL: it.Doc.URL}
		if it.Doc.Text != "" {
			d.HTML = sanitizeLegalHTML(it.Doc.Text)
		}
		out = append(out, d)
	}
	return out
}

// MiniAcceptLegal записывает согласие с документами. Из кабинета это
// единственный способ его дать: у e-mail-аккаунта чата с ботом нет.
func (a *App) MiniAcceptLegal(ctx context.Context, tgID int64) web.MiniActionDTO {
	if !a.legalCfg().Any() {
		return web.MiniActionDTO{OK: true}
	}
	if a.store != nil {
		if err := a.store.SetTermsAccepted(ctx, tgID, time.Now().UTC().Format(time.RFC3339)); err != nil {
			a.log.Warn("согласие с документами не записано", "err", err, "user", tgID)
			return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.consent_failed"))}
		}
	}
	return web.MiniActionDTO{OK: true}
}
