package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/storage"
	"remnabot/internal/yookassa"
)

func (a *App) ykConfig() model.YooKassaConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.YooKassaConfig{}
	}
	return a.botCfg.YooKassa
}

func (a *App) ykClient() *yookassa.Client {
	cfg := a.ykConfig()
	if cfg.ShopID == "" || cfg.SecretKey == "" {
		return nil
	}
	return yookassa.New(cfg.ShopID, cfg.SecretKey)
}

// ykValue нормализует цену из прайса для amount.value ЮKassa: строгий разбор
// через rubToKopecks («199,50» → «199.50»), мусор вроде «1 000 ₽» отбивается,
// а не уезжает в API с гарантированным 400 у пользователя на форме.
func ykValue(raw string) (string, bool) {
	k, ok := rubToKopecks(raw)
	if !ok || k <= 0 {
		return "", false
	}
	return kopecksToRub(k), true
}

// startYooKassa — вход в оплату через ЮKassa. Платёж всегда создаётся с
// сохранением способа оплаты, когда админ включил автоплатежи (на форме ЮKassa
// пользователь видит согласие на автоплатежи), но сами автосписания включаются
// только после явного «да» в боте — предложение приходит после успешной оплаты.
func (a *App) startYooKassa(ctx context.Context, chatID int64) {
	a.ykStart(ctx, chatID, a.autoPayAvailable())
}

// ykStart создаёт платёж в ЮKassa. save=true — просим ЮKassa сохранить способ
// оплаты, чтобы потом продлевать подписку автоматически.
func (a *App) ykStart(ctx context.Context, chatID int64, save bool) {
	lang := a.lang(chatID)
	s := a.saleOrAsk(ctx, chatID)
	if s == nil {
		return
	}
	months := s.Months
	cfg := a.ykConfig()
	fiat := a.saleFiat(s, model.PayMethodYooKassa)
	value, okPrice := ykValue(fiat)
	if !cfg.Enabled || !okPrice {
		if !okPrice && fiat != "" {
			a.payLog(ctx, model.PayMethodYooKassa, "", chatID, "error", "цена за %d мес. задана некорректно (%q) — счёт не создать", months, fiat)
		}
		a.sendHome(ctx, chatID, i18n.T(lang, "yk.no_price"))
		return
	}
	if save && (!a.autoPayAvailable() || s.traffic()) {
		save = false
	}
	client := a.ykClient()
	if client == nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "yk.not_configured"))
		return
	}
	if a.store != nil {
		_ = a.store.UpsertUser(ctx, chatID)
	}
	returnURL := gatewayReturnURL(cfg.ReturnURL)
	// См. currencyCode: проверка по длине пропускала символ «₽» (три байта),
	// и ЮKassa отвечала 400 на такой код валюты. Рублёвый фолбэк допустим
	// только для валюты сетки — чужой символ тарифа списался бы как рубли.
	saleCur := a.saleCurrency(s)
	currency := saleCur
	if !currencyCode(currency) {
		if !a.ykSaleCurrencyOK(s) {
			a.sendHome(ctx, chatID, i18n.T(lang, "yk.no_price"))
			return
		}
		currency = "RUB"
	}
	snap := a.saleSnapshot(s)
	desc := planDescFor(lang, "yk.invoice_desc", snap, months)
	if s.traffic() {
		desc = trafficInvoiceDesc(lang, snap)
	}
	payURL, extID, err := a.ykCreatePayment(ctx, chatID, months, value, currency, returnURL, desc, save, snap)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "ЮKassa", err))
		return
	}
	prompt := withPayNote(lang, model.PayMethodYooKassa, i18n.T(lang, "yk.pay_prompt", months, value+curSuffix(saleCur)))
	if s.traffic() {
		prompt = withPayNote(lang, model.PayMethodYooKassa, i18n.T(lang, "pay.prompt_traffic", desc, value+curSuffix(saleCur)))
	}
	if save {
		prompt += "\n\n" + i18n.T(lang, "ap.pay_hint")
	}
	a.sendKB(ctx, chatID, prompt, [][]models.InlineKeyboardButton{
		{{Text: i18n.T(lang, "yk.btn_pay"), URL: payURL}},
		{btn(i18n.T(lang, "yk.btn_check"), "ykc:"+extID)},
		{btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

// ykRefunded — по платежу есть возврат, выдавать нельзя.
//
// У ЮKassa статус оплаченного платежа навсегда остаётся succeeded — возврат
// создаётся отдельным объектом и виден только в refunded_amount. Проверка
// нужна во всех трёх точках выдачи (вебхук, кнопка «Проверить оплату»,
// сверка): счёт живёт сутки, а кнопка в переписке — вечно, и без неё подписка
// выдавалась за возвращённые деньги.
//
// Счёт при возврате гасим: догонять его больше незачем.
func (a *App) ykRefunded(ctx context.Context, extID string, chatID int64, pay *yookassa.Payment) bool {
	if !pay.Refunded() {
		return false
	}
	amount := pay.RefundedAmount.Value + " " + pay.RefundedAmount.Currency
	alang := a.lang(a.cfg.AdminID)
	if !pay.FullyRefunded() {
		// Частичный возврат: остаток оплачен, и платёж остаётся в выручке —
		// пометка «возвращён» сняла бы его целиком. Счёт гасим так же: выдача
		// по нему не проводится, решает администратор.
		total := pay.Amount.Value + " " + pay.Amount.Currency
		a.payLog(ctx, model.PayMethodYooKassa, extID, chatID, "partial_refund",
			"по платежу возвращено %s из %s — выдача не проводится", amount, total)
		if a.store != nil {
			a.resolveExt(ctx, a.store, extID)
		}
		a.notify(ctx, a.cfg.AdminID, i18n.T(alang, "admin.refunded_partial",
			model.PayMethodYooKassa, extID, a.userLabelByID(ctx, chatID), amount, total))
		return true
	}
	a.payLog(ctx, model.PayMethodYooKassa, extID, chatID, "refunded",
		"по платежу возвращено %s — выдача не проводится", amount)
	if a.store != nil {
		a.resolveExt(ctx, a.store, extID)
		if err := a.store.SetPaymentStatus(ctx, model.PayMethodYooKassa, extID, model.PaymentRefunded); err != nil {
			a.log.Warn("платёж не помечен возвращённым", "err", err, "ext_id", extID)
		}
	}
	a.notify(ctx, a.cfg.AdminID, i18n.T(alang, "admin.refunded",
		model.PayMethodYooKassa, extID, a.userLabelByID(ctx, chatID), amount))
	return true
}

func (a *App) onYKCheck(ctx context.Context, chatID int64, payID string) {
	lang := a.lang(chatID)
	client := a.ykClient()
	if client == nil || payID == "" {
		return
	}

	if a.store != nil {
		if done, _ := a.store.PaymentByExtID(ctx, payID); done {
			a.showMySubs(ctx, chatID)
			return
		}
	}
	pay, err := client.GetPayment(ctx, payID)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "ЮKassa", err))
		return
	}
	a.payLog(ctx, model.PayMethodYooKassa, payID, chatID, "manual_check", "status=%s paid=%v", pay.Status, pay.Paid)
	if a.ykRefunded(ctx, payID, chatID, pay) {
		a.sendHome(ctx, chatID, i18n.T(lang, "yk.refunded"))
		return
	}
	// Условия выдачи те же, что у вебхука: succeeded И paid. Ручная кнопка не
	// должна быть мягче автоматики.
	if pay.Status != "succeeded" || !pay.Paid {
		a.sendKB(ctx, chatID, i18n.T(lang, "yk.pending"), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "yk.btn_check"), "ykc:"+payID)},
			{btn(i18n.T(lang, "btn.home"), "menu:home")},
		})
		return
	}
	res, err := a.settleYooKassa(ctx, pay, payID)
	switch res {
	case ykTopUpFailed:
		a.log.Error("yookassa topup finalize", "err", err, "ext_id", payID)
	case ykNoMeta:
		// Без metadata получатель и срок неизвестны — не угадываем (нажавшему
		// кнопку и сроку «по умолчанию» выдавать нельзя).
		a.payLog(ctx, model.PayMethodYooKassa, payID, chatID, "error", "в metadata платежа нет telegram_id/months — получатель неизвестен")
		a.sendHome(ctx, chatID, i18n.T(lang, "yk.fail", "metadata"))
	case ykAlready:
		// Вебхук успел раньше, пока шёл запрос к ЮKassa: подписка выдана.
		a.showMySubs(ctx, chatID)
	case ykFailed, ykOrphan, ykHeld:
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "ЮKassa", err))
	}
}

// ykSettled — чем закончился разбор оплаченного платежа ЮKassa.
type ykSettled int

const (
	ykIssued      ykSettled = iota // подписка выдана и отправлена получателю
	ykToppedUp                     // пополнение зачислено
	ykTopUpFailed                  // пополнение не зачислено, счёт оставлен сверке
	ykNoPeriod                     // срок неизвестен, администратор извещён
	ykNoMeta                       // получатель неизвестен
	ykAlready                      // уже выдано другой доставкой
	ykHeld                         // счёт до восстановления базы, решает администратор
	ykOrphan                       // получателя удалили, администратор извещён
	ykFailed                       // выдача не удалась
)

// settleYooKassa разбирает платёж, который ЮKassa по API подтвердила
// оплаченным (succeeded и paid, возврат уже исключён). Один разбор на вебхук
// и кнопку «Проверить оплату»: кому, на какой срок и на каких условиях
// выдавать, оба обязаны решать одинаково.
func (a *App) settleYooKassa(ctx context.Context, pay *yookassa.Payment, payID string) (ykSettled, error) {
	amount := pay.Amount.Value + " " + pay.Amount.Currency
	if inv := a.trafficInvoice(ctx, payID); inv != nil {
		res, err := a.settleTraffic(ctx, inv, amount)
		switch res {
		case trafficIssued:
			return ykIssued, nil
		case trafficAlready:
			return ykAlready, nil
		case trafficHeld:
			return ykHeld, err
		case trafficOrphan:
			return ykOrphan, err
		}
		return ykFailed, err
	}
	var pending *model.PendingInvoice
	if a.store != nil {
		pending, _ = a.store.PendingByExtID(ctx, payID)
	}
	if pending != nil && pending.Purpose == "topup" {
		// Счёт гасится только после зачисления: иначе неудачное зачисление
		// уносит пополнение вместе со страховкой (сверка счёта уже не увидит).
		if err := a.finalizeTopUp(ctx, pending.TelegramID, pending.Kopecks, model.PayMethodYooKassa, amount, payID); err != nil {
			return ykTopUpFailed, err
		}
		_ = a.store.ResolvePending(ctx, pending.ID)
		return ykToppedUp, nil
	}
	chatID, _ := strconv.ParseInt(pay.Metadata["telegram_id"], 10, 64)
	months, _ := strconv.Atoi(pay.Metadata["months"])
	// Метаданные могли не дойти (платёж создан не ботом, потеря на стороне
	// платёжки) — срок и получатель лежат ещё и в строке счёта.
	if pending != nil {
		if chatID == 0 {
			chatID = pending.TelegramID
		}
		if months == 0 {
			months = pending.Months
		}
	}
	if chatID != 0 && months == 0 {
		// Деньги приняты, а срок неизвестен: молча пропускать нельзя, но и
		// повторять доставку незачем — разбирается человек.
		a.noPeriodForPayment(ctx, model.PayMethodYooKassa, payID, chatID)
		return ykNoPeriod, nil
	}
	if chatID == 0 || months == 0 {
		return ykNoMeta, nil
	}
	snap := pendingSnap(pending)
	link, expireAt, err := a.finalizePurchase(ctx, chatID, months, model.PayMethodYooKassa, amount, payID, snap)
	var held restoreHeld
	switch {
	case errors.As(err, &held):
		// Раньше дубля: такая оплата тоже «уже обработана», но человеку
		// положен свой текст, а не экран подписки.
		return ykHeld, err
	case errors.Is(err, storage.ErrDuplicateExtID):
		return ykAlready, nil
	case errors.Is(err, errOrphanPayment):
		return ykOrphan, err
	case err != nil:
		return ykFailed, err
	}
	a.saveAutoPayFromPayment(ctx, chatID, months, pay, snap)
	a.sendSubActive(ctx, chatID, link, expireAt)
	return ykIssued, nil
}

func (a *App) showYooKassaAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	cfg := a.ykConfig()
	status := i18n.T(lang, "admin.off")
	if cfg.Enabled {
		status = i18n.T(lang, "admin.on")
	}
	shop := cfg.ShopID
	if shop == "" {
		shop = i18n.T(lang, "admin.none")
	}
	secret := i18n.T(lang, "admin.no")
	if cfg.SecretKey != "" {
		secret = i18n.T(lang, "admin.yes")
	}
	ret := cfg.ReturnURL
	if ret == "" {
		ret = i18n.T(lang, "admin.none")
	}
	auto := i18n.T(lang, "admin.off")
	if cfg.AutoPay {
		auto = i18n.T(lang, "admin.on")
	}
	text := i18n.T(lang, "admin.yk_title", status, shop, secret, ret, curRUB, a.formatFiatPrices(model.PayMethodYooKassa)) +
		i18n.T(lang, "admin.yk_auto_block", auto, cfg.AutoPayDays, a.autoPayCount(ctx))
	a.sendPayKB(ctx, chatID, text, [][]models.InlineKeyboardButton{
		{toggleBtn(lang, cfg.Enabled, "yk:toggle"), btn(i18n.T(lang, "admin.btn_prices"), "yk:prices")},
		{btn(i18n.T(lang, "admin.yk_btn_shop"), "yk:shop"), btn(i18n.T(lang, "admin.yk_btn_secret"), "yk:secret")},
		{btn(i18n.T(lang, "admin.yk_btn_return"), "yk:return")},
		{btn(i18n.T(lang, "admin.yk_btn_auto"), "yk:auto"), btn(i18n.T(lang, "admin.yk_btn_autodays"), "yk:autodays")},
		{btn(i18n.T(lang, "btn.back"), "menu:paymethods"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

// autoPayCount — сколько пользователей сейчас с включённым автопродлением
// (для админского экрана).
func (a *App) autoPayCount(ctx context.Context) int {
	if a.store == nil {
		return 0
	}
	list, err := a.store.ListAutoPay(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for i := range list {
		if list[i].Enabled && list[i].MethodID != "" {
			n++
		}
	}
	return n
}

func (a *App) onYKAdmin(ctx context.Context, chatID int64, val string) {
	action, arg, _ := strings.Cut(val, ":")
	lang := a.lang(chatID)
	switch action {
	case "toggle":
		err := a.editGatewayConfig(ctx, model.PayMethodYooKassa, func(cfg *model.BotConfig) {
			cfg.YooKassa.Enabled = !cfg.YooKassa.Enabled
		})
		if a.telegramGatewaySaved(ctx, chatID, err) {
			a.showYooKassaAdmin(ctx, chatID)
		}
	case "shop":
		a.getUI(chatID).adminInput = "yk_shop"
		a.askInput(ctx, chatID, i18n.T(lang, "admin.yk_ask_shop"), "menu:yookassa")
	case "secret":
		a.getUI(chatID).adminInput = "yk_secret"
		a.askInput(ctx, chatID, i18n.T(lang, "admin.yk_ask_secret"), "menu:yookassa")
	case "return":
		a.getUI(chatID).adminInput = "yk_return"
		a.askInput(ctx, chatID, i18n.T(lang, "admin.yk_ask_return"), "menu:yookassa")
	case "auto":
		err := a.editGatewayConfig(ctx, model.PayMethodYooKassa, func(cfg *model.BotConfig) {
			cfg.YooKassa.AutoPay = !cfg.YooKassa.AutoPay
			cfg.NormalizeYooKassa()
		})
		if a.telegramGatewaySaved(ctx, chatID, err) {
			a.showYooKassaAdmin(ctx, chatID)
		}
	case "autodays":
		a.getUI(chatID).adminInput = "yk_autodays"
		a.askInput(ctx, chatID, i18n.T(lang, "admin.yk_ask_autodays"), "menu:yookassa")
	case "cur":
		a.getUI(chatID).adminInput = "yk_cur"
		a.askInput(ctx, chatID, i18n.T(lang, "admin.ask_currency"), "menu:yookassa")
	case "prices":
		a.askPriceMonth(ctx, chatID, "yk")
	case "price":
		mo, _ := strconv.Atoi(arg)
		ui := a.getUI(chatID)
		ui.adminInput = "ykprice"
		ui.priceMonths = mo
		// Старый экран правит «Базовый»: контекст карточки тарифа здесь чужой.
		ui.planCode = ""
		a.askInput(ctx, chatID, i18n.T(lang, "admin.yk_ask_price", mo), "menu:yookassa")
	}
}

// ykCreatePayment creates a YooKassa payment + pending invoice and returns the
// confirmation URL. Shared by the chat flow and the Mini App so the pending
// ExtID/format stay identical. snap — условия продажи; nil означает «Базовый
// по текущей сетке» (мини-апп и кабинет пока продают только его).
func (a *App) ykCreatePayment(ctx context.Context, chatID int64, months int, value, currency, returnURL, desc string, save bool, snap *model.PlanSnapshot) (payURL, extID string, err error) {
	client := a.ykClient()
	if client == nil {
		return "", "", fmt.Errorf("yookassa не настроена")
	}
	if a.store != nil {
		_ = a.store.UpsertUser(ctx, chatID)
	}
	if snap == nil {
		snap = a.planSnapshot(months)
	}
	traffic := snap.IsTraffic()
	what := fmt.Sprintf("purchase months=%d", months)
	if traffic {
		months, save, what = 0, false, trafficPurpose(snap)+" "+snap.Code
	}
	pay, err := client.CreatePaymentSaving(ctx, value, currency, desc, returnURL, chatID, months, snap.Code, save)
	if err != nil {
		a.payLog(ctx, model.PayMethodYooKassa, "", chatID, "invoice_error", "%s: %v", what, err)
		return "", "", err
	}
	if traffic {
		a.payLog(ctx, model.PayMethodYooKassa, pay.ID, chatID, "invoice_created", "%s amount=%s %s", what, value, currency)
		if err := a.addTrafficInvoice(ctx, model.PayMethodYooKassa, pay.ID, chatID, 0, snap); err != nil {
			return "", "", err
		}
		return pay.Confirmation.ConfirmationURL, pay.ID, nil
	}
	a.payLog(ctx, model.PayMethodYooKassa, pay.ID, chatID, "invoice_created", "purchase months=%d amount=%s %s autopay=%v", months, value, currency, save)
	if err := a.savePendingInvoice(ctx, &model.PendingInvoice{Method: model.PayMethodYooKassa, ExtID: pay.ID, TelegramID: chatID, Months: months, Snapshot: snap}); err != nil {
		return "", "", err
	}
	return pay.Confirmation.ConfirmationURL, pay.ID, nil
}
