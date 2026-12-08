package app

import (
	"context"
	"errors"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

// miniPayURL creates a payment for an external method and returns a URL the
// Mini App can open: a Telegram invoice link (invoice=true → openInvoice) for
// Stars, or a payment-page/redirect URL (openLink) for the others. It reuses
// the SAME invoice-creation cores as the chat flow, so pending-invoice ExtID
// formats are identical and the existing webhooks complete the payment.
func (a *App) miniPayURL(ctx context.Context, tgID int64, s *sale, method string, web_ bool) (string, bool, error) {
	url, invoice, err := a.miniPayURLCore(ctx, tgID, s, method, web_)
	if err != nil {
		// Ядра создания счёта пишут свои invoice_error, но отказы «метод
		// недоступен/неизвестен» терялись совсем, а источник платежа (чат,
		// мини-апп, кабинет) не был виден нигде — без него разбор жалобы
		// «не смог оплатить» упирается в догадки.
		a.payLog(ctx, method, "", tgID, "checkout_error", "источник=%s plan=%s months=%d: %v", miniSource(web_), s.planCode(), s.Months, err)
	}
	return url, invoice, err
}

// miniSource — откуда пришла попытка оплаты, для журнала.
func miniSource(web_ bool) string {
	if web_ {
		return "веб-кабинет"
	}
	return "мини-апп"
}

func (a *App) miniPayURLCore(ctx context.Context, tgID int64, s *sale, method string, web_ bool) (string, bool, error) {
	// Тот же гейт условий, что и в чате (showPlans): покупка из мини-аппа и
	// веб-кабинета не должна обходить обязательное согласие с условиями.
	if a.legalRequired(ctx, tgID) {
		return "", false, errors.New("сначала примите документы сервиса")
	}
	months := s.Months
	switch method {
	case model.PayMethodStars:
		link, err := a.starsInvoiceLink(ctx, tgID, s)
		return link, true, err

	case model.PayMethodYooKassa:
		cfg := a.ykConfig()
		value, okPrice := ykValue(a.saleFiat(s, model.PayMethodYooKassa))
		if !cfg.Enabled || !okPrice {
			return "", false, errors.New("оплата картой недоступна")
		}
		returnURL := gatewayReturnURL(cfg.ReturnURL)
		// В прайсе валюта задаётся символом («₽» — тоже три байта), поэтому
		// длины мало: нужен настоящий трёхбуквенный код, иначе ЮKassa вернёт
		// 400. Рублёвый фолбэк допустим только для валюты сетки — чужой символ
		// тарифа («$») списался бы как рубли.
		currency := a.saleCurrency(s)
		if !currencyCode(currency) {
			if !a.ykSaleCurrencyOK(s) {
				return "", false, errors.New("оплата картой недоступна")
			}
			currency = "RUB"
		}
		snap := a.saleSnapshot(s)
		desc := planDescFor(a.lang(tgID), "yk.invoice_desc", snap, months)
		if s.traffic() {
			desc = trafficInvoiceDesc(a.lang(tgID), snap)
		}
		url, _, err := a.ykCreatePayment(ctx, tgID, months, value, currency, returnURL, desc, a.autoPayAvailable(), snap)
		return url, false, err

	case model.PayMethodCryptoBot:
		cfg := a.cbConfig()
		price := a.saleBase(s)
		// Валюта тарифа ≠ валюта сетки: счёт ушёл бы с числом тарифа в чужой
		// валюте (см. saleGridCurrency).
		if !cfg.Enabled || price == "" || !a.saleGridCurrency(s) {
			return "", false, errors.New("оплата криптовалютой недоступна")
		}
		url, _, err := a.cbCreateInvoiceSnap(ctx, tgID, months, price, web_, a.saleSnapshot(s))
		return url, false, err

	case model.PayMethodPlatega:
		cfg := a.plConfig()
		value := a.saleFiat(s, model.PayMethodPlatega)
		if !cfg.Enabled || value == "" || !a.saleGridCurrency(s) || !a.plGridCurrencyOK() {
			return "", false, errors.New("оплата недоступна")
		}
		returnURL := gatewayReturnURL(cfg.ReturnURL)
		valueK, okV := rubToKopecks(value)
		if !okV || valueK <= 0 {
			return "", false, errors.New("оплата недоступна")
		}
		snap := a.saleSnapshot(s)
		desc := planDescFor(a.lang(tgID), "pl.invoice_desc", snap, months)
		if s.traffic() {
			desc = trafficInvoiceDesc(a.lang(tgID), snap)
		}
		url, _, err := a.plCreateTransactionSnap(ctx, tgID, months, float64(valueK)/100, desc, returnURL, snap)
		return url, false, err

	case model.PayMethodYooMoney:
		value := a.saleFiat(s, model.PayMethodYooMoney)
		if !a.ymSellable() || value == "" || !a.saleGridCurrency(s) || !a.plGridCurrencyOK() {
			return "", false, errors.New("оплата недоступна")
		}
		valueK, okV := rubToKopecks(value)
		if !okV || valueK <= 0 {
			return "", false, errors.New("оплата недоступна")
		}
		url, _, err := a.ymCreateInvoiceSnap(ctx, tgID, months, valueK, a.saleSnapshot(s))
		return url, false, err

	case model.PayMethodHeleket:
		price := a.saleBase(s)
		if !a.hlConfig().Enabled || price == "" || !a.saleGridCurrency(s) {
			return "", false, errors.New("оплата криптовалютой недоступна")
		}
		snap, purpose := a.saleSnapshot(s), ""
		if s.traffic() {
			purpose = trafficPurpose(snap)
		}
		url, _, err := a.hlCreateInvoiceSnap(ctx, tgID, months, price, purpose, 0, snap)
		return url, false, err

	case model.PayMethodTribute:
		if s.traffic() {
			return "", false, errUserText(i18n.T(a.lang(tgID), "trb.plan_unavailable"))
		}
		// Tribute выдаёт подписку по telegram_user_id покупателя: аккаунту
		// кабинета без Telegram (отрицательный ID) её не сопоставить.
		if tgID <= 0 {
			return "", false, errUserText(i18n.T(a.lang(tgID), "trb.mini_tg_only"))
		}
		// Ссылка — подписка Tribute, привязанная к тарифу; тариф по ней
		// узнаёт вебхук.
		url, _ := a.tributeOffer(a.lang(tgID), s.Plan, s.planCode())
		if url == "" {
			return "", false, errUserText(i18n.T(a.lang(tgID), "trb.plan_unavailable"))
		}
		if a.store != nil {
			_ = a.store.UpsertUser(ctx, tgID)
		}
		return url, false, nil
	}
	return "", false, errors.New("неизвестный способ оплаты")
}

// MiniP2P starts the P2P flow for a Mini App checkout: it delivers the payment
// card (or the approval-needed notice) into the user's bot chat — exactly like
// the chat flow — and tells the Mini App to open the bot to finish (the
// screenshot upload and admin confirmation happen in the chat).
func (a *App) MiniP2P(ctx context.Context, tgID int64, s *sale) web.MiniActionDTO {
	if a.store == nil {
		return web.MiniActionDTO{Error: "хранилище недоступно"}
	}
	_ = a.store.UpsertUser(ctx, tgID)
	u, err := a.store.GetUser(ctx, tgID)
	if err != nil {
		return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "мини-апп", err))}
	}
	if !a.p2pAllowed(u) {
		a.notifyAdminUserRequest(ctx, tgID)
		return web.MiniActionDTO{Redirect: true, Message: stripHTMLTags(i18n.T(a.lang(tgID), "mini.p2p_request"))}
	}
	if err := a.issueCardSale(ctx, tgID, s); err != nil {
		// В чат ушла уже открытая заявка — так и говорим.
		var busy *p2pBusyErr
		if errors.As(err, &busy) {
			return web.MiniActionDTO{Redirect: true, Message: stripHTMLTags(i18n.T(a.lang(tgID), "mini.p2p_open_chat"))}
		}
		// Реквизиты не выданы — мини-апп не должен звать в чат «завершить
		// оплату».
		var ut userText
		if errors.As(err, &ut) {
			return web.MiniActionDTO{Error: stripHTMLTags(ut.msg)}
		}
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.p2p_unavailable"))}
	}
	return web.MiniActionDTO{Redirect: true, Message: stripHTMLTags(i18n.T(a.lang(tgID), "mini.p2p_sent"))}
}

// MiniP2PWeb runs the P2P flow for the web cabinet: it returns the card + amount
// to show in the browser (the screenshot is uploaded back via the cabinet).
func (a *App) MiniP2PWeb(ctx context.Context, tgID int64, s *sale) web.MiniActionDTO {
	if a.store == nil {
		return web.MiniActionDTO{Error: "хранилище недоступно"}
	}
	_ = a.store.UpsertUser(ctx, tgID)
	u, _ := a.store.GetUser(ctx, tgID)
	if !a.p2pAllowedFor(tgID, u) {
		a.notifyAdminUserRequest(ctx, tgID)
		return web.MiniActionDTO{Redirect: true, Message: stripHTMLTags(i18n.T(a.lang(tgID), "mini.p2p_pending"))}
	}
	card, price, reqID, err := a.prepareP2PCardSale(ctx, tgID, s)
	if err != nil {
		var busy *p2pBusyErr
		if errors.As(err, &busy) {
			return a.miniOpenP2P(a.lang(tgID), busy.req)
		}
		// Готовый текст для человека («реквизиты не настроены») показываем
		// как есть, остальное — общей фразой.
		var ut userText
		if errors.As(err, &ut) {
			return web.MiniActionDTO{Error: stripHTMLTags(ut.msg)}
		}
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.p2p_unavailable"))}
	}
	return web.MiniActionDTO{OK: true, P2PCard: card, P2PAmount: price + curSuffix(curRUB), P2PReqID: reqID}
}

// miniP2PTopUp — пополнение переводом из мини-аппа и кабинета: реквизиты и
// загрузка чека прямо на странице, одобрение — как у оплаты переводом.
func (a *App) miniP2PTopUp(ctx context.Context, tgID, kopecks int64) web.MiniActionDTO {
	lang := a.lang(tgID)
	if a.store == nil {
		return web.MiniActionDTO{Error: "хранилище недоступно"}
	}
	_ = a.store.UpsertUser(ctx, tgID)
	u, err := a.store.GetUser(ctx, tgID)
	if err != nil {
		return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "мини-апп", err))}
	}
	if !a.p2pAllowedFor(tgID, u) {
		a.notifyAdminUserRequest(ctx, tgID)
		return web.MiniActionDTO{Redirect: true, Message: stripHTMLTags(i18n.T(lang, "mini.p2p_pending"))}
	}
	req, err := a.prepareP2PTopUp(ctx, tgID, kopecks)
	if err != nil {
		var busy *p2pBusyErr
		if errors.As(err, &busy) {
			return a.miniOpenP2P(lang, busy.req)
		}
		var ut userText
		if errors.As(err, &ut) {
			return web.MiniActionDTO{Error: stripHTMLTags(ut.msg)}
		}
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "mini.p2p_unavailable"))}
	}
	if req.Status == model.P2PSubmitted || req.Kopecks != kopecks {
		return a.miniOpenP2P(lang, req)
	}
	return web.MiniActionDTO{OK: true, P2PCard: req.Card, P2PAmount: req.Price + curSuffix(curRUB), P2PReqID: req.ID, P2PTopUp: true}
}

// miniOpenP2P отдаёт странице уже открытую заявку на перевод — с её суммой и
// реквизитами, чтобы дослать чек или отменить её на месте. Аккаунту кабинета
// по почте чата нет, и другого способа закрыть заявку у него не было бы.
func (a *App) miniOpenP2P(lang string, req *model.P2PRequest) web.MiniActionDTO {
	if req.Status == model.P2PSubmitted {
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(lang, "p2p.open_review"))}
	}
	return web.MiniActionDTO{
		OK: true, P2PCard: a.p2pReqCard(req), P2PAmount: req.Price + curSuffix(curRUB), P2PReqID: req.ID,
		P2PTopUp: req.IsTopUp(), Message: stripHTMLTags(i18n.T(lang, "mini.p2p_open_other")),
	}
}

// MiniP2PCancel отменяет свою незакрытую заявку на перевод из мини-аппа или
// кабинета — как кнопка «Отмена» под реквизитами в чате.
func (a *App) MiniP2PCancel(ctx context.Context, tgID, reqID int64) web.MiniActionDTO {
	a.p2pAdminMu.Lock()
	defer a.p2pAdminMu.Unlock()
	if a.store == nil {
		return web.MiniActionDTO{Error: "хранилище недоступно"}
	}
	r, err := a.store.GetP2PRequest(ctx, reqID)
	if err != nil || r == nil || r.TelegramID != tgID || (r.Status != model.P2PAwaiting && r.Status != model.P2PSubmitted) {
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "p2p.request_closed"))}
	}
	r.Status = model.P2PRejected
	if err := a.store.UpdateP2PRequest(ctx, r); err != nil {
		return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "мини-апп", err))}
	}
	a.removeP2PReceipt(r.ID)
	a.payLog(ctx, model.PayMethodP2P, p2pExt(r.ID), tgID, "cancelled", "отменено пользователем (%s)", "мини-апп или кабинет")
	return web.MiniActionDTO{OK: true}
}

// planInvoiceDesc — описание счёта за обычный тариф для страницы оплаты
// внешней платёжки: редактируемый ключ pay.desc_plan с названием тарифа и
// сроком. Название — обычный текст (в чате его экранирует planTitleHTML), и
// в JSON платёжки оно уходит как есть: «Тариф <VIP>» остаётся собой. Длина —
// не больше 128 символов (предел ЮKassa).
func planInvoiceDesc(lang string, snap *model.PlanSnapshot, months int) string {
	name := strings.TrimSpace(snapTitle(snap))
	desc := strings.TrimSpace(i18n.T(lang, "pay.desc_plan", name, months))
	if r := []rune(desc); len(r) > 128 {
		desc = strings.TrimSpace(string(r[:128]))
	}
	return desc
}

// planDescFor — описание счёта за обычный тариф для способа со своим ключом
// описания (yk.invoice_desc, pl.invoice_desc). Пока админ этот ключ не
// менял, везде — в чате, мини-аппе, кабинете и автосписании — одно общее
// описание pay.desc_plan. Свой текст способа главнее: установки, где его уже
// настроили, видят на странице оплаты ровно то, что задали.
func planDescFor(lang, methodKey string, snap *model.PlanSnapshot, months int) string {
	if _, own := i18n.Effective(lang, methodKey); own {
		return i18n.T(lang, methodKey, months)
	}
	return planInvoiceDesc(lang, snap, months)
}

// MiniReferral mirrors showReferral: link, referral count and bonus terms.
func (a *App) MiniReferral(ctx context.Context, tgID int64) web.MiniReferralDTO {
	cfg := a.referralCfg()
	if !cfg.Enabled {
		return web.MiniReferralDTO{Enabled: false}
	}
	count := 0
	earned := int64(0)
	if a.store != nil {
		count, _ = a.store.CountReferrals(ctx, tgID)
		if u, _ := a.store.GetUser(ctx, tgID); u != nil {
			earned = u.RefEarned
		}
	}
	return web.MiniReferralDTO{
		Enabled:       true,
		Link:          a.referralLink(ctx, tgID),
		Count:         count,
		BonusValue:    cfg.BonusValue,
		BonusKind:     cfg.BonusKind,
		OnFirstPay:    cfg.OnFirstPay,
		EarnedKopecks: earned,
		InviteeKind:   cfg.InviteeKind,
		InviteeValue:  cfg.InviteeValue,
		Percent:       cfg.Percent,
		CabinetLink:   a.cabinetReferralLink(tgID),
		CabinetFirst:  tgID < 0,
		Note:          stripHTMLTags(a.referralTrafficNote(ctx, tgID, a.lang(tgID))),
	}
}

// MiniPromo applies a promo code via the shared redeemPromo core.
func (a *App) MiniPromo(ctx context.Context, tgID int64, code string, web_ bool) web.MiniPromoDTO {
	src := model.PromoSourceMiniApp
	if web_ {
		src = model.PromoSourceWeb
	}
	msg, ok := a.redeemPromo(ctx, tgID, code, src)
	// Страница показывает сообщение обычным текстом: разметка чата там видна
	// тегами.
	return web.MiniPromoDTO{OK: ok, Message: stripHTMLTags(msg)}
}

// MiniTopUpOptions returns the same preset amounts as the chat top-up screen,
// plus the enabled top-up methods (YooKassa/CryptoBot/Heleket).
func (a *App) MiniTopUpOptions(ctx context.Context, tgID int64, web_ bool) web.MiniTopUpOptionsDTO {
	var dto web.MiniTopUpOptionsDTO
	if !a.topUpEnabled() {
		return dto
	}
	amts, maxK := a.topUpAmounts(ctx)
	for _, k := range amts {
		dto.Amounts = append(dto.Amounts, web.MiniAmountDTO{Kopecks: k, Label: kopecksToRub(k) + curSuffix(curRUB)})
	}
	// Своя сумма — с тем же потолком, что в чате.
	dto.MaxKopecks = maxK
	dto.Methods = a.topUpMethods(web_)
	return dto
}

// MiniTopUp creates a balance top-up payment via the shared topUpCreate core
// and returns the payment URL. Сумма — пресет или своя, с тем же потолком, что
// у произвольной суммы в чате (setTopUpCustom).
func (a *App) MiniTopUp(ctx context.Context, tgID int64, kopecks int64, method string, web_ bool) web.MiniActionDTO {
	if !a.topUpEnabled() {
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "topup.disabled"))}
	}
	_, maxK := a.topUpAmounts(ctx)
	if kopecks <= 0 || maxK <= 0 || kopecks > maxK {
		a.payLog(ctx, method, "", tgID, "topup_error", "недопустимая сумма kopecks=%d (максимум %d)", kopecks, maxK)
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.bad_amount"))}
	}
	if !a.topUpMethodOn(method, web_) {
		a.payLog(ctx, method, "", tgID, "topup_error", "способ пополнения недоступен (kopecks=%d)", kopecks)
		return web.MiniActionDTO{Error: stripHTMLTags(i18n.T(a.lang(tgID), "mini.topup_method"))}
	}
	if method == model.PayMethodP2P {
		return a.miniP2PTopUp(ctx, tgID, kopecks)
	}
	payURL, _, err := a.topUpCreate(ctx, tgID, kopecks, method, web_)
	if err != nil {
		a.payLog(ctx, method, "", tgID, "topup_error", "kopecks=%d: %v", kopecks, err)
		return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "мини-апп", err))}
	}
	return web.MiniActionDTO{OK: true, PayURL: payURL}
}

// MiniAutoPay отдаёт состояние автопродления для мини-аппа и веб-кабинета.
func (a *App) MiniAutoPay(ctx context.Context, tgID int64) web.MiniAutoPayDTO {
	available, on, months, title := a.AutoPayState(ctx, tgID)
	dto := web.MiniAutoPayDTO{
		Available: available,
		On:        on,
		Months:    months,
		Title:     title,
		Days:      a.autoPayCfg().AutoPayDays,
	}
	if ap := a.getAutoPay(ctx, tgID); ap != nil && ap.MethodID != "" {
		dto.CanEnable = available
	}
	return dto
}

// MiniSetAutoPay включает/выключает автопродление из мини-аппа или кабинета.
func (a *App) MiniSetAutoPay(ctx context.Context, tgID int64, on bool) web.MiniActionDTO {
	if err := a.SetAutoPayEnabled(ctx, tgID, on); err != nil {
		return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "мини-апп", err))}
	}
	return web.MiniActionDTO{OK: true}
}
