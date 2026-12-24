package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/mailer"
	"remnabot/internal/model"
	"remnabot/internal/platega"
	"remnabot/internal/storage"
)

// plGridCurrencyOK — сетка цен в рублях, и счёт Platega можно выставлять.
//
// Валюта счёта у Platega зашита рублём: провайдер работает с СБП и картами,
// публичного списка других валют у него нет, и отправлять туда «USD» наугад
// нельзя — в лучшем случае это отказ на форме, в худшем приём в рублях с
// проигнорированным полем. Поэтому при нерублёвой сетке способ просто не
// продаётся: иначе цена «10» уходила счётом на 10 ₽, и увидеть это было негде
// — и на экране, и в журнале стоял тот же рубль.
func (a *App) plGridCurrencyOK() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.plGridCurrencyOKLocked()
}

// plGridCurrencyOKLocked — то же для вызывающих, которые УЖЕ держат a.mu.
// Отдельный вход обязателен: a.mu не рекурсивный, и повторный захват из-под
// замка вешает горутину навсегда вместе со всем, что ждёт этот замок.
func (a *App) plGridCurrencyOKLocked() bool {
	if a.botCfg == nil {
		return rubCurrency("")
	}
	a.botCfg.NormalizePricing()
	return rubCurrency(a.botCfg.Pricing.Currency)
}

func (a *App) plConfig() model.PlategaConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.PlategaConfig{}
	}
	return a.botCfg.Platega
}

func (a *App) plClient() *platega.Client {
	cfg := a.plConfig()
	if cfg.MerchantID == "" || cfg.Secret == "" {
		return nil
	}
	return platega.New(cfg.MerchantID, cfg.Secret)
}

func (a *App) plMethod() int {
	return plMethodOf(a.plConfig().Method)
}

// plMethodOf приводит сохранённое значение к действующему: прежний код карт —
// к новому, пустое и незнакомое — к СБП.
func plMethodOf(m int) int {
	switch m {
	case platega.MethodCards, platega.MethodCardsLegacy:
		return platega.MethodCards
	case platega.MethodChoice:
		return platega.MethodChoice
	}
	return platega.MethodSBP
}

// plMethodLog — метод для журнала платежей: код Platega либо choice.
func plMethodLog(m int) string {
	if m == platega.MethodChoice {
		return "choice"
	}
	return strconv.Itoa(m)
}

// plMethodNext — порядок переключения кнопкой: СБП → карты → выбор на
// странице Platega → СБП.
func plMethodNext(m int) int {
	switch plMethodOf(m) {
	case platega.MethodSBP:
		return platega.MethodCards
	case platega.MethodCards:
		return platega.MethodChoice
	}
	return platega.MethodSBP
}

func plPayload(chatID int64, months int) string {
	return fmt.Sprintf("telegram_id=%d&months=%d", chatID, months)
}

// plTopUpPayload — payload счёта на пополнение: topup — сумма в копейках.
func plTopUpPayload(chatID, kopecks int64) string {
	return fmt.Sprintf("telegram_id=%d&topup=%d", chatID, kopecks)
}

func parsePlPayload(payload string) (telegramID int64, months int) {
	telegramID, months, _ = parsePlPayloadAll(payload)
	return
}

// parsePlPayloadAll разбирает payload целиком; topUpK > 0 — счёт на
// пополнение баланса.
func parsePlPayloadAll(payload string) (telegramID int64, months int, topUpK int64) {
	payload = strings.ReplaceAll(payload, "&amp;", "&")
	if !strings.Contains(payload, "=") && strings.Contains(payload, "%3D") {
		if dec, err := url.QueryUnescape(payload); err == nil {
			payload = dec
		}
	}
	for _, part := range strings.FieldsFunc(payload, func(r rune) bool { return r == '&' || r == ';' }) {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "telegram_id":
			telegramID, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		case "months":
			months, _ = strconv.Atoi(strings.TrimSpace(v))
		case "topup":
			topUpK, _ = strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		}
	}
	return
}

func (a *App) startPlatega(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	s := a.saleOrAsk(ctx, chatID)
	if s == nil {
		return
	}
	months := s.Months
	cfg := a.plConfig()
	value := a.saleFiat(s, model.PayMethodPlatega)
	// Валюта тарифа ≠ валюта сетки: Platega считает в рублях, и число тарифа
	// в чужой валюте списалось бы как рубли. Вторая половина той же проверки —
	// plGridCurrencyOK: сетка тоже обязана быть рублёвой.
	if !cfg.Enabled || value == "" || !a.saleGridCurrency(s) || !a.plGridCurrencyOK() {
		a.sendHome(ctx, chatID, i18n.T(lang, "pl.no_price"))
		return
	}
	client := a.plClient()
	if client == nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "pl.not_configured"))
		return
	}
	if a.store != nil {
		_ = a.store.UpsertUser(ctx, chatID)
	}
	returnURL := gatewayReturnURL(cfg.ReturnURL)
	// Строгий разбор цены: parseAmountRub на «1 000» дал бы счёт на 1 ₽ при
	// выдаче полной подписки (та же грабля, что закрыта у Heleket).
	valueK, okV := rubToKopecks(value)
	if !okV || valueK <= 0 {
		a.payLog(ctx, model.PayMethodPlatega, "", chatID, "invoice_error", "цена %q не разобрана — счёт не выставлен", value)
		a.sendHome(ctx, chatID, i18n.T(lang, "pl.no_price"))
		return
	}
	amount := float64(valueK) / 100
	snap := a.saleSnapshot(s)
	desc := planDescFor(lang, "pl.invoice_desc", snap, months)
	prompt := i18n.T(lang, "pl.pay_prompt", months, value+curSuffix(curRUB))
	if s.traffic() {
		desc = trafficInvoiceDesc(lang, snap)
		prompt = i18n.T(lang, "pay.prompt_traffic", desc, value+curSuffix(curRUB))
	}
	redirect, txID, err := a.plCreateTransactionSnap(ctx, chatID, months, amount, desc, returnURL, snap)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "Platega", err))
		return
	}
	a.sendKB(ctx, chatID, withPayNote(lang, model.PayMethodPlatega, prompt), [][]models.InlineKeyboardButton{
		{{Text: i18n.T(lang, "pl.btn_pay"), URL: redirect}},
		{btn(i18n.T(lang, "pl.btn_check"), "plc:"+txID)},
		{btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

func (a *App) onPLCheck(ctx context.Context, chatID int64, txID string) {
	lang := a.lang(chatID)
	client := a.plClient()
	if client == nil || txID == "" {
		return
	}
	if a.store != nil {
		if done, _ := a.store.PaymentByExtID(ctx, txID); done {
			a.showMySubs(ctx, chatID)
			return
		}
	}
	tx, err := client.GetTransaction(ctx, txID)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "Platega", err))
		return
	}
	a.payLog(ctx, model.PayMethodPlatega, txID, chatID, "manual_check", "status=%s", tx.Status)
	if !strings.EqualFold(tx.Status, "CONFIRMED") {
		a.sendKB(ctx, chatID, i18n.T(lang, "pl.pending"), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "pl.btn_check"), "plc:"+txID)},
			{btn(i18n.T(lang, "btn.home"), "menu:home")},
		})
		return
	}
	a.finalizePlatega(ctx, txID, tx)
}

func (a *App) finalizePlatega(ctx context.Context, txID string, tx *platega.Transaction) {
	if a.store == nil {
		return
	}
	amount := fmt.Sprintf("%.2f %s", tx.Amount, tx.Currency)
	if inv := a.trafficInvoice(ctx, txID); inv != nil {
		_, _ = a.settleTraffic(ctx, inv, amount)
		return
	}
	if p, _ := a.store.PendingByExtID(ctx, txID); p != nil && p.Purpose == "topup" {
		// Зачисляется сумма счёта; расхождение с суммой Platega — в журнал.
		if strings.EqualFold(tx.Currency, "RUB") && int64(math.Round(tx.Amount*100)) != p.Kopecks {
			a.payLog(ctx, model.PayMethodPlatega, txID, p.TelegramID, "amount_mismatch", "счёт на %d коп., Platega сообщила %.2f RUB", p.Kopecks, tx.Amount)
		}
		// Счёт гасится ТОЛЬКО после успешного зачисления. Иначе неудача
		// зачисления снимала страховку: сверка больше не увидела бы этот счёт,
		// и деньги, принятые эквайером, не попали бы на баланс никогда.
		if err := a.finalizeTopUp(ctx, p.TelegramID, p.Kopecks, model.PayMethodPlatega, amount, txID); err != nil {
			a.log.Error("platega topup finalize", "err", err, "ext_id", txID)
			return
		}
		_ = a.store.ResolvePending(ctx, p.ID)
		return
	}
	chatID, months, topUpK := parsePlPayloadAll(tx.Payload)
	if chatID == 0 || months == 0 {
		if p, _ := a.store.PendingByExtID(ctx, txID); p != nil {
			if chatID == 0 {
				chatID = p.TelegramID
			}
			if months == 0 {
				months = p.Months
			}
		}
	}
	if chatID == 0 {
		a.payLog(ctx, model.PayMethodPlatega, txID, 0, "error", "оплата подтверждена, но получатель неизвестен: нет payload и pending-счёта")
		return
	}
	// Пополнение без строки счёта опознаётся по topup в payload. Без этой
	// ветки деньги за пополнение ушли бы в «срок не определён».
	if months == 0 && topUpK > 0 {
		if err := a.finalizeTopUp(ctx, chatID, topUpK, model.PayMethodPlatega, amount, txID); err != nil {
			a.log.Error("platega topup finalize", "err", err, "ext_id", txID)
		}
		return
	}
	if months == 0 {
		a.payLog(ctx, model.PayMethodPlatega, txID, chatID, "error", "срок не восстановлен ни из payload, ни из строки счёта; payload=%q", tx.Payload)
		a.noPeriodForPayment(ctx, model.PayMethodPlatega, txID, chatID)
		return
	}
	link, expireAt, err := a.finalizePurchase(ctx, chatID, months, model.PayMethodPlatega, amount, txID, a.pendingSnapshot(ctx, txID))
	if err != nil {
		// Дубль — уведомление и кнопка «Проверить» пришли разом: выдал первый.
		if !errors.Is(err, errOrphanPayment) && !errors.Is(err, storage.ErrDuplicateExtID) {
			a.log.Error("platega finalize", "err", err, "tx", txID)
		}
		return
	}
	a.sendSubActive(ctx, chatID, link, expireAt)
}

func (a *App) showPlategaAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	cfg := a.plConfig()
	status := i18n.T(lang, "admin.off")
	if cfg.Enabled {
		status = i18n.T(lang, "admin.on")
	}
	merchant := cfg.MerchantID
	if merchant == "" {
		merchant = i18n.T(lang, "admin.none")
	}
	secret := i18n.T(lang, "admin.no")
	if cfg.Secret != "" {
		secret = i18n.T(lang, "admin.yes")
	}
	ret := cfg.ReturnURL
	if ret == "" {
		ret = i18n.T(lang, "admin.none")
	}
	method := i18n.T(lang, "pl.method_sbp")
	switch plMethodOf(cfg.Method) {
	case platega.MethodCards:
		method = i18n.T(lang, "pl.method_cards")
	case platega.MethodChoice:
		method = i18n.T(lang, "pl.method_choice")
	}
	text := i18n.T(lang, "pl.title", status, merchant, secret, ret, method)
	a.sendPayKB(ctx, chatID, text, [][]models.InlineKeyboardButton{
		{toggleBtn(lang, cfg.Enabled, "pl:toggle"), btn(i18n.T(lang, "pl.btn_method"), "pl:method")},
		{btn(i18n.T(lang, "pl.btn_merchant"), "pl:merchant"), btn(i18n.T(lang, "pl.btn_secret"), "pl:secret")},
		{btn(i18n.T(lang, "pl.btn_return"), "pl:return")},
		{btn(i18n.T(lang, "btn.back"), "menu:paymethods"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

func (a *App) onPlategaAdmin(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	switch val {
	case "toggle":
		err := a.editGatewayConfig(ctx, model.PayMethodPlatega, func(cfg *model.BotConfig) {
			cfg.Platega.Enabled = !cfg.Platega.Enabled
		})
		if a.telegramGatewaySaved(ctx, chatID, err) {
			a.showPlategaAdmin(ctx, chatID)
		}
	case "method":
		err := a.editGatewayConfig(ctx, model.PayMethodPlatega, func(cfg *model.BotConfig) {
			cfg.Platega.Method = plMethodNext(cfg.Platega.Method)
		})
		if a.telegramGatewaySaved(ctx, chatID, err) {
			a.showPlategaAdmin(ctx, chatID)
		}
	case "merchant":
		a.getUI(chatID).adminInput = "pl_merchant"
		a.askInput(ctx, chatID, i18n.T(lang, "pl.ask_merchant"), "menu:platega")
	case "secret":
		a.getUI(chatID).adminInput = "pl_secret"
		a.askInput(ctx, chatID, i18n.T(lang, "pl.ask_secret"), "menu:platega")
	case "return":
		a.getUI(chatID).adminInput = "pl_return"
		a.askInput(ctx, chatID, i18n.T(lang, "pl.ask_return"), "menu:platega")
	}
}

func (a *App) setPlategaField(ctx context.Context, chatID int64, field, text string) {
	text = strings.TrimSpace(text)
	var update model.AdminGatewayUpdate
	switch field {
	case "pl_merchant":
		update.Identifier = &text
	case "pl_secret":
		update.Secret = &text
	case "pl_return":
		if text != "" && !validGatewayReturnURL(text) {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "pay.return_url_bad"))
			return
		}
		update.ReturnURL = &text
	default:
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		return
	}
	if a.telegramGatewaySaved(ctx, chatID, a.AdminWebSetGateway(ctx, model.PayMethodPlatega, update)) {
		a.showPlategaAdmin(ctx, chatID)
	}
}

// plBuyer — покупатель для Platega. Аккаунт, заведённый по почте, передаёт
// свою почту — и после привязки Telegram тоже: Platega связывает платежи
// человека по одному адресу. Telegram-пользователь без такого аккаунта —
// числовой ID с доменом telegram.org (ID не меняется, в отличие от ника).
// Почту не нашли — передаём только ID, адрес тогда спросит платёжная форма.
func (a *App) plBuyer(ctx context.Context, chatID int64) platega.Buyer {
	if chatID == 0 {
		return platega.Buyer{}
	}
	b := platega.Buyer{UserID: strconv.FormatInt(chatID, 10)}
	if a.store == nil {
		if chatID > 0 {
			b.Email = b.UserID + "@telegram.org"
		}
		return b
	}
	wu, err := a.store.GetWebUserByTgID(ctx, chatID)
	switch {
	case err == nil && wu != nil && mailer.ValidAddress(wu.Email):
		b.Email = wu.Email
	case chatID > 0:
		b.Email = b.UserID + "@telegram.org"
	default:
		a.log.Warn("platega: почта покупателя не найдена", "tg_id", chatID, "err", err)
	}
	return b
}

// plCreateTransactionSnap creates a Platega transaction + pending record and
// returns the redirect URL. Shared by chat flow and Mini App. snap == nil
// означает «Базовый по текущей сетке».
func (a *App) plCreateTransactionSnap(ctx context.Context, chatID int64, months int, amount float64, desc, returnURL string, snap *model.PlanSnapshot) (redirect, txID string, err error) {
	client := a.plClient()
	if client == nil {
		return "", "", fmt.Errorf("platega не настроена")
	}
	if a.store != nil {
		_ = a.store.UpsertUser(ctx, chatID)
	}
	payload, what := plPayload(chatID, months), fmt.Sprintf("purchase months=%d", months)
	if snap.IsTraffic() {
		payload = plPayload(chatID, 0) + "&kind=" + trafficPurpose(snap)
		what = trafficPurpose(snap) + " " + snap.Code
	}
	method := a.plMethod()
	tx, err := client.CreateTransaction(ctx, method, amount, "RUB", desc, returnURL, payload, a.plBuyer(ctx, chatID))
	if err != nil {
		a.payLog(ctx, model.PayMethodPlatega, "", chatID, "invoice_error", "%s: %v", what, err)
		return "", "", err
	}
	a.payLog(ctx, model.PayMethodPlatega, tx.ID, chatID, "invoice_created", "%s amount=%.2f RUB method=%s", what, amount, plMethodLog(method))
	if snap.IsTraffic() {
		if err := a.addTrafficInvoice(ctx, model.PayMethodPlatega, tx.ID, chatID, 0, snap); err != nil {
			return "", "", err
		}
		return tx.Redirect, tx.ID, nil
	}
	if snap == nil {
		snap = a.planSnapshot(months)
	}
	if err := a.savePendingInvoice(ctx, &model.PendingInvoice{Method: model.PayMethodPlatega, ExtID: tx.ID, TelegramID: chatID, Months: months, Snapshot: snap}); err != nil {
		return "", "", err
	}
	return tx.Redirect, tx.ID, nil
}

// plCreateTopUp выставляет счёт Platega на пополнение баланса. Счёт всегда в
// рублях: баланс ведётся в копейках ₽.
func (a *App) plCreateTopUp(ctx context.Context, chatID, kopecks int64, desc, returnURL string) (redirect, txID string, err error) {
	client := a.plClient()
	if client == nil {
		return "", "", fmt.Errorf("platega не настроена")
	}
	if kopecks <= 0 {
		return "", "", fmt.Errorf("platega: сумма пополнения %d коп", kopecks)
	}
	amount := float64(kopecks) / 100
	method := a.plMethod()
	tx, err := client.CreateTransaction(ctx, method, amount, "RUB", desc, returnURL, plTopUpPayload(chatID, kopecks), a.plBuyer(ctx, chatID))
	if err != nil {
		a.payLog(ctx, model.PayMethodPlatega, "", chatID, "invoice_error", "topup kopecks=%d: %v", kopecks, err)
		return "", "", err
	}
	a.payLog(ctx, model.PayMethodPlatega, tx.ID, chatID, "invoice_created", "topup kopecks=%d amount=%.2f RUB method=%s", kopecks, amount, plMethodLog(method))
	if err := a.savePendingInvoice(ctx, &model.PendingInvoice{Method: model.PayMethodPlatega, ExtID: tx.ID, TelegramID: chatID, Purpose: purposeTopUp, Kopecks: kopecks}); err != nil {
		return "", "", err
	}
	return tx.Redirect, tx.ID, nil
}
