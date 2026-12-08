package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/storage"
)

func rubToKopecks(s string) (int64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	if s == "" {
		return 0, false
	}
	whole, frac := s, "0"
	if i := strings.IndexByte(s, '.'); i >= 0 {
		whole, frac = s[:i], s[i+1:]
	}
	if whole == "" {
		whole = "0"
	}
	for len(frac) < 2 {
		frac += "0"
	}
	frac = frac[:2]
	w, e1 := strconv.ParseInt(whole, 10, 64)
	f, e2 := strconv.ParseInt(frac, 10, 64)
	if e1 != nil || e2 != nil || w < 0 || f < 0 {
		return 0, false
	}
	return w*100 + f, true
}

// parseRubInput — сумма, набранная человеком: только цифры и до двух знаков
// после запятой. «1.000.000», «10.000» и «1.55x» не угадываются, а
// отклоняются — для денег лучше переспросить.
func parseRubInput(s string) (int64, bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", "."))
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || len(whole) > 9 || (hasDot && (frac == "" || len(frac) > 2)) {
		return 0, false
	}
	for _, c := range whole + frac {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	return rubToKopecks(s)
}

func kopecksToRub(k int64) string {
	sign, n := "", uint64(k)
	if k < 0 {
		sign, n = "-", -n
	}
	if n%100 == 0 {
		return sign + strconv.FormatUint(n/100, 10)
	}
	return fmt.Sprintf("%s%d.%02d", sign, n/100, n%100)
}

func (a *App) userBalance(ctx context.Context, chatID int64) int64 {
	if a.store == nil {
		return 0
	}
	u, _ := a.store.GetUser(ctx, chatID)
	if u == nil {
		return 0
	}
	return u.Balance
}

func (a *App) showBalance(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	bal := a.userBalance(ctx, chatID)
	caption := i18n.T(lang, "balance.head", kopecksToRub(bal))
	table, best, planLine := "", 0, ""
	if a.forecastShown() {
		table, best, planLine = a.balanceForecast(ctx, chatID, lang, bal)
	}
	if table != "" {
		hdr := i18n.T(lang, "balance.forecast_hdr")
		if planLine != "" {
			hdr = i18n.T(lang, "balance.forecast_plan", planLine)
		}
		caption += "\n\n" + hdr + "\n" + table
		if best > 0 {
			caption += "\n" + i18n.T(lang, "balance.max_months", best)
		}
	}
	caption += "\n\n" + i18n.T(lang, "balance.autopay_note")
	// Про вывод говорим прямо и всегда: баланс тратится только внутри бота.
	caption += "\n" + i18n.T(lang, "balance.no_withdraw")
	topRow := []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.buy"), "menu:buy")}
	if a.topUpOpen(false) {
		topRow = append([]models.InlineKeyboardButton{btn(i18n.T(lang, "balance.btn_topup"), "menu:topup")}, topRow...)
	}
	a.sendPayKB(ctx, chatID, caption, [][]models.InlineKeyboardButton{
		topRow,
		{btn(i18n.T(lang, "btn.promo"), "pr:enterw")},
		{btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

// balanceForecast — таблица «на сколько хватит баланса». Считает по тарифу
// покупателя (снимок последней сделки): прогноз по чужой сетке обещал бы
// человеку не его цены. Без своего тарифа — а также для «Базового»,
// выключенного, удалённого или тарифа в чужой валюте — по сетке, как раньше.
// Третье значение — подпись тарифа для заголовка ("" — прогноз по сетке).
func (a *App) balanceForecast(ctx context.Context, chatID int64, lang string, balKopecks int64) (string, int, string) {
	list, plan := a.forecastEntries(ctx, chatID)
	title := ""
	if plan != nil {
		title = planTitleHTML(lang, plan)
	}
	// Обычные строки, а не таблица в <pre>: на телефоне таблица переносилась,
	// а Telegram добавлял к блоку кнопку «Копировать код».
	var sb strings.Builder
	mo := escapeHTMLText(i18n.T(lang, "balance.mo"))
	lastsLabel := escapeHTMLText(i18n.T(lang, "balance.col_lasts"))
	best := 0
	rows := 0
	for _, e := range list {
		k, ok := rubToKopecks(e.price)
		if !ok || k <= 0 {
			continue
		}
		rows++
		count := int(balKopecks / k)
		total := count * e.months
		if total > best {
			best = total
		}
		lasts := "—"
		if count > 0 {
			lasts = fmt.Sprintf("%d× ≈ %d %s", count, total, mo)
		}
		if rows > 1 {
			sb.WriteString("\n")
		}
		fmt.Fprintf(&sb, "• %d %s — %s · %s: %s", e.months, mo, escapeHTMLText(e.price+curSuffix(curRUB)), lastsLabel, lasts)
	}
	if rows == 0 {
		return "", 0, ""
	}
	return sb.String(), best, title
}

// forecastEntry — срок и его цена для прогноза «на сколько хватит баланса».
type forecastEntry struct {
	months int
	price  string
}

// forecastEntries — сроки для прогноза: по тарифу покупателя (снимок последней
// сделки), а без своего тарифа — а также для «Базового», выключенного,
// удалённого или тарифа в чужой валюте — по сетке. Второе значение — тариф,
// по которому посчитано (nil — по сетке).
func (a *App) forecastEntries(ctx context.Context, chatID int64) ([]forecastEntry, *model.Plan) {
	var list []forecastEntry
	if a.onTrafficPlan(ctx, chatID) {
		return nil, nil
	}
	if code := a.userPlanCode(ctx, chatID); code != "" && code != model.PlanCodeBase {
		if p, err := a.planByCode(ctx, code); err == nil && p != nil && p.Enabled && a.saleGridCurrency(&sale{Plan: p}) {
			for i := range p.Durations {
				d := &p.Durations[i]
				if d.Months > 0 && d.Base != "" {
					list = append(list, forecastEntry{d.Months, d.Base})
				}
			}
			if len(list) > 0 {
				return list, p
			}
		}
	}
	pr := a.pricing()
	for _, mo := range model.PlanMonths {
		if base := pr.Base[mo]; base != "" {
			list = append(list, forecastEntry{mo, base})
		}
	}
	return list, nil
}

// topUpAmounts — пресеты пополнения и потолок произвольной суммы.
//
// Раньше и то и другое считалось только по сетке «Базового», и цену тарифа по
// ссылке дороже её максимума нельзя было положить на баланс одним платежом.
// Теперь потолок учитывает ВСЕ включённые тарифы, а пресеты — только тарифы
// публичных режимов: кнопка с ценой скрытого тарифа выдавала бы её всем.
func (a *App) topUpAmounts(ctx context.Context) ([]int64, int64) {
	pr := a.pricing()
	seen := map[int64]bool{}
	var amts []int64
	var maxK int64
	for _, mo := range model.PlanMonths {
		k, ok := rubToKopecks(pr.Base[mo])
		if !ok || k <= 0 || seen[k] {
			continue
		}
		seen[k] = true
		amts = append(amts, k)
		if k > maxK {
			maxK = k
		}
	}
	if plans, err := a.planList(ctx); err == nil {
		for i := range plans {
			p := &plans[i]
			if !p.Enabled {
				continue
			}
			// Цены тарифа в чужой валюте — не рубли: ни в пресеты, ни в
			// потолок (с баланса такой тариф всё равно не продаётся).
			if p.Currency != "" && p.Currency != pr.Currency {
				continue
			}
			mode := model.NormalizeAvailability(p.Availability)
			hidden := mode == model.PlanAvailList || mode == model.PlanAvailLink
			if p.IsTraffic() {
				t := trafficTerms(p)
				if k, ok := rubToKopecks(t.Price); ok && k > 0 {
					if k > maxK {
						maxK = k
					}
					if !hidden && !seen[k] {
						seen[k] = true
						amts = append(amts, k)
					}
				}
				for _, pk := range t.Packs {
					if k, ok := rubToKopecks(pk.Price); ok && k > maxK {
						maxK = k
					}
				}
				continue
			}
			for j := range p.Durations {
				d := &p.Durations[j]
				if d.Months <= 0 {
					continue
				}
				k, ok := rubToKopecks(d.Base)
				if !ok || k <= 0 {
					continue
				}
				if k > maxK {
					maxK = k
				}
				if hidden || seen[k] {
					continue
				}
				seen[k] = true
				amts = append(amts, k)
			}
		}
	}
	sort.Slice(amts, func(i, j int) bool { return amts[i] < amts[j] })
	// Кнопок — не больше восьми: длинный прайс превращал бы экран пополнения
	// в простыню. Потолок при этом считается по всем ценам.
	if len(amts) > 8 {
		amts = amts[:8]
	}
	return amts, maxK
}

func (a *App) showTopUp(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	if !a.topUpOpen(false) {
		a.showBalance(ctx, chatID)
		return
	}
	bal := a.userBalance(ctx, chatID)
	amts, _ := a.topUpAmounts(ctx)
	var rows [][]models.InlineKeyboardButton
	var row []models.InlineKeyboardButton
	for _, k := range amts {
		row = append(row, btn(kopecksToRub(k)+curSuffix(curRUB), "top:amt:"+strconv.FormatInt(k, 10)))
		if len(row) == 2 {
			rows = append(rows, row)
			row = nil
		}
	}
	if len(row) > 0 {
		rows = append(rows, row)
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "topup.btn_custom"), "top:custom")})
	rows = append(rows, navBack(lang, "menu:buy"))
	a.sendPayKB(ctx, chatID, i18n.T(lang, "topup.title", kopecksToRub(bal))+"\n\n"+i18n.T(lang, "balance.no_withdraw"), rows)
}

func (a *App) onTopUp(ctx context.Context, chatID int64, val string) {
	action, arg, _ := strings.Cut(val, ":")
	lang := a.lang(chatID)
	if !a.topUpEnabled() {
		// Кнопка могла остаться в старом сообщении: гейтим действие, а не вид.
		a.showBalance(ctx, chatID)
		return
	}
	switch action {
	case "amt":
		k, _ := strconv.ParseInt(arg, 10, 64)
		amts, _ := a.topUpAmounts(ctx)
		ok := false
		for _, v := range amts {
			if v == k {
				ok = true
				break
			}
		}
		if !ok {
			a.showTopUp(ctx, chatID)
			return
		}
		a.getUI(chatID).topUpKopecks = k
		a.showTopUpMethods(ctx, chatID)
	case "custom":
		a.getUI(chatID).awaitTopUp = true
		ask := i18n.T(lang, "topup.ask_amount")
		if _, maxK := a.topUpAmounts(ctx); maxK > 0 {
			ask = i18n.T(lang, "topup.ask_amount_max", kopecksToRub(maxK))
		}
		a.sendKB(ctx, chatID, ask,
			[][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.cancel"), "top:cancel")}})
	case "cancel":
		a.getUI(chatID).awaitTopUp = false
		a.showTopUp(ctx, chatID)
	case "m":
		a.startTopUp(ctx, chatID, arg)
	}
}

func (a *App) setTopUpCustom(ctx context.Context, chatID int64, text string) {
	ui := a.getUI(chatID)
	ui.awaitTopUp = false
	if !a.topUpEnabled() {
		a.showBalance(ctx, chatID)
		return
	}
	k, ok := parseRubInput(text)
	if !ok || k <= 0 {
		a.sendKB(ctx, chatID, i18n.T(a.lang(chatID), "topup.bad_amount"),
			[][]models.InlineKeyboardButton{navBack(a.lang(chatID), "menu:topup")})
		return
	}
	if _, maxK := a.topUpAmounts(ctx); maxK > 0 && k > maxK {
		a.sendKB(ctx, chatID, i18n.T(a.lang(chatID), "topup.too_much", kopecksToRub(maxK)),
			[][]models.InlineKeyboardButton{navBack(a.lang(chatID), "menu:topup")})
		return
	}
	ui.topUpKopecks = k
	a.showTopUpMethods(ctx, chatID)
}

// topUpMethodFull — короткий код способа пополнения → полное имя способа.
var topUpMethodFull = map[string]string{
	"p2p": model.PayMethodP2P,
	"yk":  model.PayMethodYooKassa,
	"cb":  model.PayMethodCryptoBot,
	"pl":  model.PayMethodPlatega,
	"hl":  model.PayMethodHeleket,
	"ym":  model.PayMethodYooMoney,
}

// topUpMethods — включённые способы пополнения в порядке показа. Один список
// на чат, мини-апп и кабинет; web — сайт, иначе Telegram: способы, снятые с
// места в «Доступности», отсеиваются.
func (a *App) topUpMethods(web bool) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.botCfg
	if c == nil {
		return nil
	}
	var out []string
	for _, m := range a.topUpMethodsLocked(c) {
		if payAccessLocked(c, topUpMethodFull[m], web) {
			out = append(out, m)
		}
	}
	return out
}

// topUpMethodsLocked — включённые способы пополнения без учёта места.
func (a *App) topUpMethodsLocked(c *model.BotConfig) []string {
	var out []string
	if c.P2P.Enabled {
		out = append(out, model.PayMethodP2P)
	}
	if c.YooKassa.Enabled {
		out = append(out, "yk")
	}
	if c.CryptoBot.Enabled {
		out = append(out, "cb")
	}
	if c.Platega.Enabled {
		out = append(out, "pl")
	}
	if c.Heleket.Enabled {
		out = append(out, "hl")
	}
	if c.YooMoney.Enabled && c.YooMoney.Ready() && a.publicBaseURLLocked() != "" {
		out = append(out, "ym")
	}
	return out
}

// topUpOpen — пополнение есть в этом месте: включено и осталось хоть одним
// способом. Решает только, показывать ли «Пополнить» и кошелёк в меню: сами
// действия по-прежнему проверяют topUpEnabled и способ.
func (a *App) topUpOpen(web bool) bool {
	return a.topUpEnabled() && len(a.topUpMethods(web)) > 0
}

func (a *App) topUpMethodOn(method string, web bool) bool {
	for _, m := range a.topUpMethods(web) {
		if m == method {
			return true
		}
	}
	return false
}

func (a *App) showTopUpMethods(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	k := a.getUI(chatID).topUpKopecks
	if k <= 0 {
		a.showTopUp(ctx, chatID)
		return
	}
	var rows [][]models.InlineKeyboardButton
	for _, m := range a.topUpMethods(false) {
		full := topUpMethodFull[m]
		if m == model.PayMethodP2P {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "method.p2p_btn", methodName(lang, full)), "top:m:"+m)})
			continue
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "method."+m+"_btn", methodName(lang, full), kopecksToRub(k)+curSuffix(curRUB)), "top:m:"+m)})
	}
	if len(rows) == 0 {
		// Админу — что включить, покупателю — куда писать. Раньше все видели
		// админскую инструкцию «Включите ЮKassa или CryptoBot», хотя такой
		// кнопки у них нет.
		key := "topup.unavailable"
		if chatID == a.cfg.AdminID {
			key = "topup.no_methods"
		}
		a.sendPayKB(ctx, chatID, i18n.T(lang, key), [][]models.InlineKeyboardButton{homeRow(lang)})
		return
	}
	rows = append(rows, navBack(lang, "menu:topup"))
	a.sendPayKB(ctx, chatID, i18n.T(lang, "topup.choose_method", kopecksToRub(k)), rows)
}

func (a *App) startTopUp(ctx context.Context, chatID int64, method string) {
	lang := a.lang(chatID)
	if !a.topUpEnabled() {
		a.showBalance(ctx, chatID)
		return
	}
	// Кнопка способа могла пролежать в переписке: за это время способ могли
	// выключить, а согласие с документами — сбросить.
	if !a.topUpMethodOn(method, false) {
		a.sendHome(ctx, chatID, i18n.T(lang, "topup.unavailable"))
		return
	}
	if a.legalRequired(ctx, chatID) {
		a.askLegal(ctx, chatID)
		return
	}
	k := a.getUI(chatID).topUpKopecks
	if k <= 0 {
		a.showTopUp(ctx, chatID)
		return
	}
	if _, maxK := a.topUpAmounts(ctx); maxK > 0 && k > maxK {
		a.getUI(chatID).topUpKopecks = 0
		a.sendKB(ctx, chatID, i18n.T(lang, "topup.too_much", kopecksToRub(maxK)),
			[][]models.InlineKeyboardButton{navBack(lang, "menu:topup")})
		return
	}
	// Перевод на карту — не счёт шлюза, а заявка с чеком и ручным одобрением.
	if method == model.PayMethodP2P {
		a.startP2PTopUp(ctx, chatID, k)
		return
	}
	rub := kopecksToRub(k)
	payURL, checkExtID, err := a.topUpCreate(ctx, chatID, k, method, false)
	if err != nil {
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "счёт на пополнение", err))
		return
	}
	checkCB := "ykc:" + checkExtID
	payBtn := i18n.T(lang, "yk.btn_pay")
	checkBtn := i18n.T(lang, "yk.btn_check")
	switch method {
	case "cb":
		checkCB = "cbc:" + checkExtID + ":0"
		payBtn = i18n.T(lang, "cb.btn_pay")
		checkBtn = i18n.T(lang, "cb.btn_check")
	case "pl":
		checkCB = "plc:" + checkExtID
		payBtn = i18n.T(lang, "pl.btn_pay")
		checkBtn = i18n.T(lang, "pl.btn_check")
	case "hl":
		checkCB = "hlc:" + checkExtID
		payBtn = i18n.T(lang, "hl.btn_pay")
		checkBtn = i18n.T(lang, "hl.btn_check")
	case "ym":
		checkCB = "ymc:" + checkExtID
		payBtn = i18n.T(lang, "ym.btn_pay")
		checkBtn = i18n.T(lang, "ym.btn_check")
	}
	full := topUpMethodFull[method]
	a.sendKB(ctx, chatID, withPayNote(lang, full, i18n.T(lang, "topup.pay_prompt", rub)), [][]models.InlineKeyboardButton{
		{{Text: payBtn, URL: payURL}},
		{btn(checkBtn, checkCB)},
		{btn(i18n.T(lang, "btn.home"), "menu:home")},
	})
}

// topUpCreate creates a balance top-up invoice (Purpose "topup") via YooKassa
// ("yk"), CryptoBot ("cb"), Platega ("pl") or Heleket ("hl") and returns the
// pay URL plus the check ExtID.
// For "cb" the returned ExtID is the bare invoice id (caller adds the "cb:"
// prefix where needed). Shared by the chat flow and the Mini App so the pending
// record format stays identical for the webhooks.
// web — запрос пришёл из браузерного кабинета, а не из мини-аппа Telegram.
// Признак нужен CryptoBot: ссылка мини-аппа вне Telegram не открывается.
func (a *App) topUpCreate(ctx context.Context, chatID int64, k int64, method string, web bool) (payURL, checkExtID string, err error) {
	lang := a.lang(chatID)
	// Последний рубеж: сюда приходят и чат, и мини-апп, и веб-кабинет.
	if !a.topUpEnabled() {
		return "", "", errUserText(i18n.T(lang, "topup.disabled"))
	}
	// Выключенный способ не принимает пополнений, даже если ключи остались:
	// кнопка могла сохраниться в старом сообщении.
	if !a.topUpMethodOn(method, web) {
		return "", "", errUserText(i18n.T(lang, "topup.unavailable"))
	}
	rub := kopecksToRub(k)
	if a.store != nil {
		_ = a.store.UpsertUser(ctx, chatID)
	}
	switch method {
	case "yk":
		client := a.ykClient()
		if client == nil {
			return "", "", errUserText(i18n.T(lang, "yk.not_configured"))
		}
		ret := gatewayReturnURL(a.ykConfig().ReturnURL)
		pay, e := client.CreatePayment(ctx, rub, "RUB", i18n.T(lang, "topup.invoice_desc"), ret, chatID, 0)
		if e != nil {
			a.payLog(ctx, model.PayMethodYooKassa, "", chatID, "invoice_error", "topup kopecks=%d: %v", k, e)
			return "", "", fmt.Errorf("шлюз ЮKassa: счёт на пополнение: %w", e)
		}
		a.payLog(ctx, model.PayMethodYooKassa, pay.ID, chatID, "invoice_created", "topup kopecks=%d", k)
		if e := a.savePendingInvoice(ctx, &model.PendingInvoice{Method: model.PayMethodYooKassa, ExtID: pay.ID, TelegramID: chatID, Purpose: "topup", Kopecks: k}); e != nil {
			return "", "", e
		}
		return pay.Confirmation.ConfirmationURL, pay.ID, nil
	case "cb":
		client := a.cbClient()
		if client == nil {
			return "", "", errUserText(i18n.T(lang, "cb.not_configured"))
		}
		// Баланс ведётся в рублях, поэтому счёт на пополнение всегда в RUB.
		// Описание задаём явно: по умолчанию клиент пишет «Subscription N mo»,
		// и при N=0 плательщик видел бы «подписка на 0 мес.».
		inv, e := client.CreateInvoice(ctx, rub, "RUB", a.cbConfig().Asset, i18n.T(lang, "topup.invoice_desc"), chatID, 0)
		if e != nil {
			a.payLog(ctx, model.PayMethodCryptoBot, "", chatID, "invoice_error", "topup kopecks=%d: %v", k, e)
			return "", "", fmt.Errorf("шлюз CryptoBot: счёт на пополнение: %w", e)
		}
		extID := "cb:" + strconv.FormatInt(inv.InvoiceID, 10)
		a.payLog(ctx, model.PayMethodCryptoBot, extID, chatID, "invoice_created", "topup kopecks=%d", k)
		if e := a.savePendingInvoice(ctx, &model.PendingInvoice{Method: model.PayMethodCryptoBot, ExtID: extID, TelegramID: chatID, Purpose: "topup", Kopecks: k}); e != nil {
			return "", "", e
		}
		// Из браузерного кабинета — веб-ссылка: ссылку мини-аппа вне Telegram
		// открыть нечем. У покупки этот выбор давно есть, у пополнения не было.
		payURL := inv.MiniAppInvoiceURL
		if web && inv.WebAppInvoiceURL != "" {
			payURL = inv.WebAppInvoiceURL
		}
		if payURL == "" {
			payURL = inv.BotInvoiceURL
		}
		return payURL, strconv.FormatInt(inv.InvoiceID, 10), nil
	case "ym":
		payURL, label, e := a.ymCreateTopUp(ctx, chatID, k)
		if e != nil {
			var ut userText
			if errors.As(e, &ut) {
				return "", "", e
			}
			return "", "", fmt.Errorf("шлюз ЮMoney: счёт на пополнение: %w", e)
		}
		return payURL, label, nil
	case "pl":
		if a.plClient() == nil {
			return "", "", errUserText(i18n.T(lang, "pl.not_configured"))
		}
		redirect, txID, e := a.plCreateTopUp(ctx, chatID, k, i18n.T(lang, "topup.invoice_desc"), gatewayReturnURL(a.plConfig().ReturnURL))
		if e != nil {
			return "", "", fmt.Errorf("шлюз Platega: счёт на пополнение: %w", e)
		}
		return redirect, txID, nil
	case "hl":
		if a.hlClient() == nil {
			return "", "", errUserText(i18n.T(lang, "hl.not_configured"))
		}
		payURL, uuid, e := a.hlCreateInvoice(ctx, chatID, 0, rub, purposeTopUp, k)
		if e != nil {
			return "", "", fmt.Errorf("шлюз Heleket: счёт на пополнение: %w", e)
		}
		return payURL, uuid, nil
	}
	return "", "", errUserText(i18n.T(lang, "topup.unavailable"))
}

// savePendingInvoice пишет строку счёта. Без неё оплату не находит сверка, а
// вебхук не знает условий сделки, поэтому ссылку на оплату без строки не
// отдаём.
func (a *App) savePendingInvoice(ctx context.Context, pi *model.PendingInvoice) error {
	if a.store == nil {
		return nil
	}
	if err := a.store.AddPendingInvoice(ctx, pi); err != nil {
		a.payLog(ctx, pi.Method, pi.ExtID, pi.TelegramID, "invoice_error", "строка счёта не сохранена, ссылка не выдана: %v", err)
		return fmt.Errorf("строка счёта: %w", err)
	}
	return nil
}

func (a *App) finalizeTopUp(ctx context.Context, chatID int64, kopecks int64, method, amount, extID string) error {
	if a.store == nil {
		return nil
	}
	// Пользователя удалили, а оплата пришла позже: не заводим его заново с
	// деньгами, а зовём админа — так же, как это делает сверка счетов.
	if u, err := a.store.GetUser(ctx, chatID); err == nil && u == nil {
		a.payLog(ctx, method, extID, chatID, stageOrphanPaid, "пополнение на удалённого пользователя: %s", amount)
		alang := a.lang(a.cfg.AdminID)
		a.notify(ctx, a.cfg.AdminID, i18n.T(alang, "admin.orphan_payment",
			escapeName(method), escapeName(extID), escapeName(amount), chatID))
		return nil
	}
	// Счёт до восстановления базы: зачислять второй раз нельзя, решает админ.
	// Для вызывающего это успех — счёт закрыт, повторять нечего.
	if a.holdRestoredPayment(ctx, method, model.P2PPurposeTopUp, 0, amount, chatID, extID) {
		if hasChat(chatID) {
			a.notify(ctx, chatID, a.restoreHeldErr(chatID).Error())
		}
		return nil
	}
	// Запись платежа и зачисление — одной транзакцией. Порознь сбой между
	// ними оставлял барьер повтора стоять при нулевом балансе, и пополнение
	// пропадало навсегда: повторную доставку гасил тот же барьер, а сверка
	// закрывала счёт.
	if err := a.store.AddPaymentAndBalance(ctx, &model.Payment{
		TelegramID: chatID, Method: method, Amount: amount, Status: model.PaymentPaid, ExtID: extID, Comment: "topup",
	}, kopecks); err != nil {
		if errors.Is(err, storage.ErrDuplicateExtID) {
			a.payLog(ctx, method, extID, chatID, "duplicate", "пополнение уже зачислено")
			return nil
		}
		a.payLog(ctx, method, extID, chatID, "error", "зачисление пополнения: %v", err)
		return err
	}
	a.payLog(ctx, method, extID, chatID, "topup_credited", "kopecks=%d amount=%s", kopecks, amount)
	// Чек «Мой налог» — только по платежам ЮKassa.
	if method == model.PayMethodYooKassa {
		a.fiscalize(float64(kopecks)/100, "Пополнение баланса")
	}
	if !hasChat(chatID) {
		return nil
	}
	lang := a.lang(chatID)
	a.notifyKB(ctx, chatID, i18n.T(lang, "topup.done", kopecksToRub(kopecks), kopecksToRub(a.userBalance(ctx, chatID))),
		[][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.buy"), "menu:buy")}})
	return nil
}

// refundBalance возвращает списанные деньги после неудачной выдачи.
//
// Контекст берётся фоновый, а не тот, в котором провалилась выдача: запрос из
// мини-аппа или кабинета мог уже отмениться по таймауту, и возврат тем же
// контекстом молча не выполнился бы — деньги остались бы списанными. Неудача
// возврата не проглатывается: она идёт в журнал ошибкой и уходит админу.
func (a *App) refundBalance(chatID int64, kopecks int64, cause error) {
	if a.store == nil || kopecks <= 0 {
		return
	}
	// Возврат денег нельзя бросить на полпути: moneyContext переживает сигнал
	// остановки, см. App.Drain.
	ctx := a.moneyContext()
	// Ровно одна попытка, без повторов. Начисление баланса не идемпотентно
	// (balance = balance + N) и не прикрыто барьером по ключу сделки, а самый
	// частый способ получить ошибку — потерянный ОТВЕТ на уже применённую
	// запись. Повтор в этом случае вернул бы деньги дважды, то есть менял бы
	// потерю на кражу. Неудачу зовём разбирать руками — это и надёжнее, и
	// честнее.
	err := a.store.AddBalance(ctx, chatID, kopecks)
	alang := a.lang(a.cfg.AdminID)
	if err != nil {
		a.payLog(ctx, "balance", "", chatID, "error", "возврат не прошёл: %d коп. списаны и не возвращены: %v", kopecks, err)
		a.notify(ctx, a.cfg.AdminID, i18n.T(alang, "admin.refund_failed", a.userLabelByID(ctx, chatID), kopecksToRub(kopecks)))
		return
	}
	a.payLog(ctx, "balance", "", chatID, "balance_refund", "kopecks=%d возвращены после ошибки выдачи", kopecks)
	// Отказ мог прийти уже ПОСЛЕ того, как панель применила продление — обрыв
	// или таймаут на чтении ответа выглядят так же, как честный отказ. Деньги
	// вернули, а подписка могла остаться: отличить это по ответу панели нельзя,
	// поэтому зовём админа сверить вручную.
	if panelStateUnknown(cause) {
		a.notify(ctx, a.cfg.AdminID, i18n.T(alang, "admin.refund_unclear", a.userLabelByID(ctx, chatID), kopecksToRub(kopecks)))
	}
}

// panelStateUnknown — отказ, после которого нельзя утверждать, что панель
// ничего не изменила: обрыв связи или истёкший срок ожидания ответа.
func panelStateUnknown(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	msg := err.Error()
	// Обрыв на ЧТЕНИИ ответа — тот самый случай, ради которого всё это: PATCH
	// панель применила, а ответ не доехал. Такая ошибка приходит от декодера
	// и слова «нет связи с панелью» не содержит.
	for _, s := range []string{
		"нет связи с панелью",
		"unexpected EOF",
		"connection reset",
		"broken pipe",
		"EOF",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	// Шлюзовые коды: запрос до панели мог дойти и примениться, а ответ
	// подменил прокси. 5xx самой панели сюда не входит — она отвечает сама,
	// значит про своё состояние знает.
	for _, s := range []string{"HTTP 502", "HTTP 503", "HTTP 504"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// balanceExtID — ключ сделки для оплаты с баланса.
//
// У внешних платёжек ключ приходит от провайдера, и по нему ядро выдачи
// отсекает повторы. У баланса ключа не было (передавалась пустая строка), а
// пустой ключ выключает барьер целиком: и шардовый замок, и проверку
// «уже выдано», и частичный уникальный индекс (он покрывает только ext_id <> ”).
// Поэтому два одновременных нажатия списывали дважды и дважды продлевали.
//
// Ключ обязан быть стабильным для ПОВТОРА ОДНОГО нажатия и разным для разных
// покупок, иначе законная «ещё месяц через минуту» упёрлась бы в барьер
// навсегда. Различителем служит отпечаток момента выбора: время создания
// намерения покупки (оно перезаписывается при каждом новом выборе срока и
// удаляется после успешной сделки), а где намерения нет (мини-апп, кабинет) —
// конец срока ДО покупки: он сдвигается каждой выдачей.
//
// Пустой различитель означает «различить нечем» — тогда ключ не выдаётся и
// поведение остаётся прежним, без барьера, но и без риска заблокировать
// законную покупку.
func balanceExtID(tgID int64, planCode string, months int, discriminator string) string {
	if discriminator == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(discriminator))
	return fmt.Sprintf("bal:%d:%s:%d:%x", tgID, planCode, months, sum[:6])
}

func (a *App) payFromBalance(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	s := a.saleOrAsk(ctx, chatID)
	if s == nil {
		return
	}
	// Момент выбора берётся из намерения покупки; ошибку чтения игнорируем —
	// тогда ключа сделки не будет и поведение останется прежним.
	res := a.payBalance(ctx, chatID, s, false, func() string {
		if in, ierr := a.buyIntent(ctx, chatID); ierr == nil && in != nil {
			return in.CreatedAt
		}
		return ""
	})
	switch res.kind {
	case balCurrency:
		// Отдельная ветка: раньше сюда попадало «Тарифы пока не настроены» —
		// человеку, стоящему на карточке настроенного тарифа.
		a.sendHome(ctx, chatID, i18n.T(lang, "buy.currency_mismatch",
			curSymbol(a.saleCurrency(s)), curSymbol(a.pricing().Currency)))
	case balNoPrice:
		a.sendHome(ctx, chatID, i18n.T(lang, "buy.no_plans"))
	case balNoStore:
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
	case balAlready, balJustBought:
		a.showMySubs(ctx, chatID)
	case balDeductFailed:
		a.sendHome(ctx, chatID, a.clientErr(ctx, chatID, "списание с баланса", res.err))
	case balNoFunds:
		rows := [][]models.InlineKeyboardButton{}
		if a.topUpOpen(false) {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "balance.btn_topup"), "menu:topup")})
		}
		rows = append(rows, homeRow(lang))
		a.sendKB(ctx, chatID, i18n.T(lang, "balance.not_enough", kopecksToRub(res.kopecks), kopecksToRub(a.userBalance(ctx, chatID))), rows)
	case balFailed:
		a.sendHome(ctx, chatID, i18n.T(lang, "balance.pay_fail", a.clientErr(ctx, chatID, "оплата с баланса", res.err)))
	case balRefunded:
		a.showMySubs(ctx, chatID)
	case balIssued:
		if s.Pack != nil {
			a.showPackDone(ctx, chatID, s.Pack.GB)
			return
		}
		a.sendSubActive(ctx, chatID, res.link, res.expireAt)
	}
}

// balancePaid — чем закончилась оплата с баланса.
type balancePaid int

const (
	balIssued       balancePaid = iota // подписка выдана
	balCurrency                        // тариф в другой валюте, с баланса не продаётся
	balNoPrice                         // цены на этот срок нет
	balNoStore                         // хранилище недоступно
	balJustBought                      // повторное нажатие сразу после покупки
	balAlready                         // эта сделка уже выполнена
	balDeductFailed                    // списание не прошло, деньги не тронуты
	balNoFunds                         // на балансе не хватает
	balFailed                          // выдача не удалась, деньги возвращены
	balRefunded                        // пакет некуда добавить: стоимость вернулась на баланс
)

type balanceResult struct {
	kind           balancePaid
	kopecks        int64
	link, expireAt string
	err            error
}

// payBalance — оплата с баланса, одна на чат, мини-апп и кабинет: проверки,
// списание, выдача и возврат при отказе обязаны совпадать, где бы человек ни
// нажал кнопку.
//
// discr отличает эту сделку от следующей такой же (см. balanceExtID) и
// читается под замком. concurrent — запросы приходят параллельно (веб, в
// отличие от чата, где апдейты идут по очереди): покупка идёт под замком и
// оставляет отметку «только что куплено».
func (a *App) payBalance(ctx context.Context, tgID int64, s *sale, concurrent bool, discr func() string) balanceResult {
	months := s.Months
	priceStr := a.saleBase(s)
	kopecks, ok := rubToKopecks(priceStr)
	// Баланс живёт в рублях: тариф в другой валюте с баланса не продаётся —
	// иначе «5 $» молча списались бы как «5 ₽».
	if !a.saleGridCurrency(s) {
		return balanceResult{kind: balCurrency}
	}
	if priceStr == "" || !ok || kopecks <= 0 {
		return balanceResult{kind: balNoPrice}
	}
	if a.store == nil {
		return balanceResult{kind: balNoStore}
	}
	keyCode := s.planCode()
	if s.Pack != nil {
		keyCode += "/" + s.Pack.ID
	}
	buyKey := strconv.FormatInt(tgID, 10) + "|" + keyCode + "|" + strconv.Itoa(months)
	if concurrent {
		// Ключ сделки ниже строится из состояния, ПРОЧИТАННОГО ДО списания, а
		// оно сдвигается каждой выдачей: второй запрос, успевший прочитать его
		// после первой выдачи, получал другой ключ и списывал деньги во второй
		// раз. Замок закрывает окно, а отметка — двойной тап с паузой, когда
		// ключ уже заведомо разошёлся.
		clk := &a.checkoutLk[extLockIndex(buyKey)]
		clk.Lock()
		defer clk.Unlock()
		if a.boughtJustNow(buyKey) {
			a.payLog(ctx, "balance", "", tgID, "duplicate", "повторное нажатие: покупка только что выполнена")
			return balanceResult{kind: balJustBought}
		}
	}
	// Ключ сделки — до списания: по нему отсекается двойное нажатие.
	extID := balanceExtID(tgID, keyCode, months, discr())
	if extID != "" {
		if done, derr := a.store.PaymentByExtID(ctx, extID); derr == nil && done {
			// Первое нажатие уже выдало подписку. Денег не трогаем вовсе —
			// иначе списали бы и тут же вернули, оставив в журнале пугающий
			// откат вместо честного «уже куплено».
			a.payLog(ctx, "balance", extID, tgID, "duplicate", "повторное нажатие: покупка уже выполнена")
			return balanceResult{kind: balAlready}
		}
	}
	// Снимок — до списания: после DeductBalance отказ по любой причине означает
	// возврат денег, и лишних причин отказа быть не должно.
	snap := a.saleSnapshot(s)
	deducted, err := a.store.DeductBalance(ctx, tgID, kopecks)
	if err != nil {
		return balanceResult{kind: balDeductFailed, err: err}
	}
	if !deducted {
		return balanceResult{kind: balNoFunds, kopecks: kopecks}
	}
	a.payLog(ctx, "balance", extID, tgID, "balance_deducted", "kopecks=%d plan=%s months=%d", kopecks, s.planCode(), months)
	var link, expireAt string
	if s.traffic() {
		var d dealDone
		d, err = a.closeTrafficDeal(ctx, tgID, "balance", priceStr+curSuffix(curRUB), extID, snap, false)
		link, expireAt = d.link, d.expireAt
		if err == nil && d.refunded {
			return balanceResult{kind: balRefunded}
		}
	} else {
		link, expireAt, err = a.finalizePurchase(ctx, tgID, months, "balance", priceStr+curSuffix(curRUB), extID, snap)
	}
	if err != nil {
		// Дубль поймало ядро выдачи (второе нажатие прошло проверку выше, пока
		// первое ещё не записало платёж): деньги вернуть, но это не сбой —
		// подписка выдана первым нажатием.
		if errors.Is(err, storage.ErrDuplicateExtID) {
			a.refundBalance(tgID, kopecks, nil)
			return balanceResult{kind: balAlready}
		}
		a.refundBalance(tgID, kopecks, err)
		return balanceResult{kind: balFailed, err: err}
	}
	if concurrent {
		a.markBought(buyKey)
	}
	return balanceResult{kind: balIssued, kopecks: kopecks, link: link, expireAt: expireAt}
}

// forecastShown — показывать ли в кошельке блок «На сколько хватит».
func (a *App) forecastShown() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.botCfg == nil || !a.botCfg.Wallet.HideForecast
}

// topUpEnabled — можно ли класть деньги на баланс. Оплата с баланса от этой
// настройки не зависит: реферальные начисления и промокоды приходят на баланс
// и при выключенном пополнении, тратить их надо чем-то.
func (a *App) topUpEnabled() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return true
	}
	if !a.botCfg.Wallet.Init {
		return true
	}
	return a.botCfg.Wallet.TopUp
}
