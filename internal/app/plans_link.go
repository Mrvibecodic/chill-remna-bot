package app

import (
	"context"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Тариф по прямой ссылке: t.me/<бот>?start=plan_<ключ>. Ключ — код тарифа,
// пока ссылку не перевыпускали (см. model.Plan.LinkKey).
//
// Ссылка — единственная дверь к тарифу в режиме «по ссылке» и удобная дверь к
// любому другому доступному тарифу. Код неперебираем (12 знаков из 27-буквенного
// алфавита), но перебор всё равно троттлится: неудачные попытки открыть тариф
// считаются на человека, и после лимита бот замолкает на окно.

const (
	// planLinkFailLimit / planLinkFailWindow — сколько неудачных попыток
	// открыть тариф по коду разрешено в окно. Лимит щедрый для человека с
	// опечаткой в ссылке и тесный для перебора.
	planLinkFailLimit  = 5
	planLinkFailWindow = 10 * time.Minute
)

// planLinkThrottled — превышен ли лимит неудачных попыток.
// planLinkGlobalLimit — потолок неудачных попыток по всему боту.
//
// Лимит на человека обходится новым аккаунтом: регистрация бесплатна, а
// сгенерированный ботом код перебрать нереально — но заданный админом вручную
// может быть коротким (минимум три знака), и распределённый перебор словарных
// «vip», «pro», «max» занимал часы. Порог заведомо выше честного трафика:
// обычный человек по чужим ссылкам не ходит вовсе.
const planLinkGlobalLimit = 60

// planLinkGlobalThrottled — перебор идёт сразу с многих аккаунтов.
//
// Осознанная цена: выжигая этот счётчик, можно на время закрыть открытие
// ссылок всем. Поэтому порог высокий, окно короткое, а срабатывание пишется в
// журнал отдельной строкой — это сигнал атаки, а не рядовой отказ.
func (a *App) planLinkGlobalThrottled() bool {
	now := time.Now()
	a.thrMu.Lock()
	defer a.thrMu.Unlock()
	kept := a.planLinkGlobalFails[:0]
	for _, t := range a.planLinkGlobalFails {
		if now.Sub(t) < planLinkFailWindow {
			kept = append(kept, t)
		}
	}
	a.planLinkGlobalFails = kept
	return len(kept) >= planLinkGlobalLimit
}

func (a *App) planLinkThrottled(chatID int64) bool {
	now := time.Now()
	a.thrMu.Lock()
	defer a.thrMu.Unlock()
	fails := a.planLinkFails[chatID]
	kept := fails[:0]
	for _, t := range fails {
		if now.Sub(t) < planLinkFailWindow {
			kept = append(kept, t)
		}
	}
	if a.planLinkFails != nil {
		a.planLinkFails[chatID] = kept
	}
	return len(kept) >= planLinkFailLimit
}

// planLinkFail фиксирует неудачную попытку.
func (a *App) planLinkFail(chatID int64) {
	a.thrMu.Lock()
	defer a.thrMu.Unlock()
	if a.planLinkFails == nil {
		a.planLinkFails = map[int64][]time.Time{}
	}
	now := time.Now()
	a.planLinkFails[chatID] = append(a.planLinkFails[chatID], now)
	a.planLinkGlobalFails = append(a.planLinkGlobalFails, now)
}

// planLink — прямая ссылка на тариф ("" — имя бота неизвестно).
func (a *App) planLink(ctx context.Context, p *model.Plan) string {
	u := a.botUsername(ctx)
	if u == "" || p == nil {
		return ""
	}
	return "https://t.me/" + u + "?start=plan_" + p.PlanLinkKey()
}

// planByLinkKey — тариф по ключу из ссылки; nil, nil — ключ ничего не
// открывает. Код подходит только тарифу, ссылку которого не перевыпускали:
// перевыпуск и нужен, чтобы утёкшая ссылка с кодом перестала работать.
func (a *App) planByLinkKey(ctx context.Context, key string) (*model.Plan, error) {
	p, err := a.planOrBase(ctx, key)
	if err != nil {
		return nil, err
	}
	if p != nil && p.MatchesLinkKey(key) {
		return p, nil
	}
	plans, err := a.planList(ctx)
	if err != nil {
		return nil, err
	}
	for i := range plans {
		if plans[i].LinkKey != "" && plans[i].LinkKey == key {
			cp := plans[i]
			return &cp, nil
		}
	}
	return nil, nil
}

// linkPlanGate — продаётся ли тариф «по ссылке» по нажатию кнопки.
//
//   - Ссылку не перевыпускали: ключ ссылки — сам код, и знающий код может
//     открыть ссылку и так. Гейт ничего не добавил бы, а кнопки, показанные
//     до перезапуска бота, ломал бы.
//   - Ссылку перевыпускали: код уже не допуск (он в старой ссылке и в старых
//     кнопках). Проходит кнопка с действующим ключом (её рисует карточка,
//     открытая по новой ссылке; переживает перезапуск, гаснет при следующем
//     перевыпуске), свой тариф (продление) или свежая отметка «открывал по
//     ссылке» (мини-апп и кабинет).
//
// key — ключ из кнопки ("" — кнопка без ключа).
func (a *App) linkPlanGate(ctx context.Context, p *model.Plan, chatID int64, key string) bool {
	if p == nil || model.NormalizeAvailability(p.Availability) != model.PlanAvailLink || p.LinkKey == "" {
		return true
	}
	if key != "" && p.MatchesLinkKey(key) {
		return true
	}
	return a.linkSaleAllowed(ctx, chatID, p.Code)
}

// linkKeySuffix — хвост «:<ключ>» для кнопок покупки тарифа «по ссылке» с
// перевыпущенной ссылкой (см. linkPlanGate). Только если карточку открыли
// действующим ключом: «Назад» после перевыпуска не должен выдать новый ключ
// тому, кто пришёл по старому. У остальных тарифов пусто — кнопки прежние.
func linkKeySuffix(p *model.Plan, key string) string {
	if p == nil || p.LinkKey == "" || key != p.LinkKey || model.NormalizeAvailability(p.Availability) != model.PlanAvailLink {
		return ""
	}
	return ":" + key
}

// resumePlanOffer — карточка тарифа после «Принимаю» документы: та же, что
// была отложена, с той же проверкой доступа, что у кнопки покупки. Через
// openPlanLink нельзя: после перевыпуска код ссылкой уже не открывается.
func (a *App) resumePlanOffer(ctx context.Context, chatID int64, m *offerMemo) {
	lang := a.lang(chatID)
	p, err := a.planOrBase(ctx, m.code)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	if p == nil || !p.Enabled || !planSellsAnything(p) || !a.planAccessibleFor(ctx, p, chatID) ||
		!a.linkPlanGate(ctx, p, chatID, m.view.linkKey) {
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	a.showPlanOfferView(ctx, chatID, p, m.view)
}

// openPlanLink обрабатывает /start plan_<код>.
//
// Ответ на «не нашли» ровно один — «тариф недоступен»: несуществующий код,
// выключенный тариф и тариф, недоступный этому покупателю, снаружи выглядят
// одинаково, иначе ссылки перебором подтверждали бы существование тарифов.
func (a *App) openPlanLink(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	if a.planLinkThrottled(chatID) || a.planLinkGlobalBlocked(ctx, chatID) {
		// Лимит перебора: молчим. Легитимный человек с опечаткой уже пять раз
		// видел «тариф недоступен» — тишина здесь понятнее, чем шестое.
		a.log.Warn("ссылка на тариф: лимит попыток", "user", chatID)
		return
	}
	if !model.ValidPlanCode(code) {
		a.planLinkFail(chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.link_unknown"))
		return
	}
	p, err := a.planByLinkKey(ctx, code)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	if p == nil || !p.Enabled || !a.planAccessibleFor(ctx, p, chatID) {
		a.planLinkFail(chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.link_unknown"))
		return
	}
	// Открытый в чате тариф можно купить и в мини-аппе.
	a.linkPlanOpen(chatID, p.Code)
	// Карточка, открытая ссылкой, рисует кнопки с ключом этой ссылки (см.
	// linkPlanGate): они переживают перезапуск бота.
	a.showPlanOfferView(ctx, chatID, p, offerView{linkKey: code})
}

// offerView — как показать карточку тарифа: с плашкой (продление), с «назад
// к списку» (пришли из витрины) и с кнопкой «выбрать другой тариф».
type offerView struct {
	// note — строка над карточкой (например, «условия изменились»).
	note string
	// backToList — кнопка «назад» к списку тарифов.
	backToList bool
	// switchPlan — кнопка «выбрать другой тариф» (продление).
	switchPlan bool
	// promo — кнопка промокода: тариф один, и карточка заменяет витрину.
	promo bool
	// linkKey — ключ ссылки, которой открыта карточка: кнопки покупки несут
	// его, пока он действующий (linkKeySuffix). Заполняется только из
	// openPlanLink и из нажатой кнопки с ключом — карточка, показанная иначе
	// («Назад», продление), ключа не выдаёт.
	linkKey string
}

// offerMemo — карточка тарифа и то, как она была показана.
type offerMemo struct {
	code string
	view offerView
}

// showPlanOfferView — экран одного тарифа: описание и кнопки сроков с ценами.
func (a *App) showPlanOfferView(ctx context.Context, chatID int64, p *model.Plan, view offerView) {
	lang := a.lang(chatID)
	if a.trialLockNotice(ctx, chatID) {
		return
	}
	if a.legalRequired(ctx, chatID) {
		// После «Принимаю» человека вернёт на этот же экран (см. onTerms):
		// пришедший по ссылке на скрытый тариф не должен потерять его на
		// витрине «Базового».
		a.getUI(chatID).pendingPlanOffer = &offerMemo{code: p.Code, view: view}
		a.askLegal(ctx, chatID)
		return
	}
	ui := a.getUI(chatID)
	ui.pendingPlanOffer = nil
	ui.lastOffer = &offerMemo{code: p.Code, view: view}
	if p.IsTraffic() {
		a.showTrafficOffer(ctx, chatID, p, view)
		return
	}

	var rows [][]models.InlineKeyboardButton
	cur := planCurrencyOr(p, a.pricing().Currency)
	for i := range p.Durations {
		d := &p.Durations[i]
		if d.Months <= 0 || d.Base == "" {
			continue
		}
		label := i18n.T(lang, "buy.plan_btn", d.Months, d.Base+curSuffix(cur))
		if s := discountLabel(lang, p, d); s != "" {
			label += " " + s
		}
		rows = append(rows, []models.InlineKeyboardButton{
			btn(label, "plb:"+p.Code+":"+strconv.Itoa(d.Months)+linkKeySuffix(p, view.linkKey)),
		})
	}
	if len(rows) == 0 {
		a.sendKB(ctx, chatID, i18n.T(lang, "buy.no_plans"), [][]models.InlineKeyboardButton{homeRow(lang)})
		return
	}
	if view.switchPlan {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "buy.btn_switch_plan"), "menu:buy")})
	}
	if view.promo {
		rows = append(rows, promoRow(lang))
	}
	if view.backToList {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "menu:buy"), btn(i18n.T(lang, "btn.home"), "menu:home")})
	} else {
		rows = append(rows, homeRow(lang))
	}

	var b strings.Builder
	if view.note != "" {
		b.WriteString(view.note)
		b.WriteString("\n\n")
	}
	if a.store != nil {
		// «Чаще всего выбирают» — только если такой срок есть у ЭТОГО тарифа:
		// подпись по чужому сроку читалась бы как сбой.
		if months, total := a.mostPopularPlan(ctx); months > 0 && total >= popularThreshold {
			if d := p.Duration(months); d != nil && d.Base != "" {
				b.WriteString(i18n.T(lang, "buy.popular", months))
				b.WriteString("\n\n")
			}
		}
	}
	b.WriteString(i18n.T(lang, "plans.offer_title", planCardTitleHTML(lang, p)))
	if desc := strings.TrimSpace(p.Description); desc != "" {
		b.WriteString("\n\n")
		b.WriteString(html.EscapeString(desc))
	}
	// Смена тарифа: остаток не сгорает — говорим об этом прямо на карточке.
	// Точный сдвиг в днях (по соотношению цен) покажет экран способов оплаты:
	// он зависит от выбранного срока.
	if a.switchingFrom(ctx, chatID, p.Code) != "" {
		b.WriteString("\n\n")
		b.WriteString(i18n.T(lang, "buy.switch_note"))
	}
	if line := a.planGeoText(ctx, lang, p); line != "" {
		b.WriteString("\n\n")
		b.WriteString(line)
	}
	def, defOK := a.hwidDefaults(ctx)
	dev := func(d *model.PlanDuration) devShown { return planDevShown(p, d, def, defOK) }
	if terms := planTermsTextSep(lang, p, dev, "\n\n"); terms != "" {
		b.WriteString("\n\n")
		b.WriteString(terms)
	}
	// Опция доп-подписки — после условий тарифа: у неё свои трафик и страны,
	// рядом с основными их легко перепутать. Видна только там, где продаётся.
	if a.planAddSubOn(p) {
		name, desc := a.addSubTexts(lang, p)
		b.WriteString("\n\n")
		b.WriteString(i18n.T(lang, "buy.addsub_line", html.EscapeString(name)))
		if desc != "" {
			b.WriteString("\n")
			b.WriteString(html.EscapeString(desc))
		}
		if terms := a.addSubTermsText(ctx, lang, p); terms != "" {
			b.WriteString("\n")
			b.WriteString(terms)
		}
	}
	b.WriteString("\n\n")
	b.WriteString(i18n.T(lang, "plans.offer_choose"))
	a.sendKBSection(ctx, chatID, assets.SectionBuySubscription, b.String(), rows)
}

// planCardTitleHTML — заголовок карточки тарифа для покупателя: значок,
// заданный в админке, а без него — дефолтная коробка.
func planCardTitleHTML(lang string, p *model.Plan) string {
	if strings.TrimSpace(p.Icon) != "" {
		return planTitleHTML(lang, p)
	}
	cp := *p
	cp.Icon = "📦"
	return planTitleHTML(lang, &cp)
}

// planTermsText — условия тарифа для карточки покупателя: трафик и устройства.
// Значения одинаковы у всех продаваемых сроков — одной строкой; различаются —
// с разбивкой по срокам. dev — лимит устройств срока (свой у тарифа или по
// умолчанию панели); nil — только свой. Тариф, у которого показать нечего ни
// у одного срока, строку устройств не показывает.
func planTermsText(lang string, p *model.Plan, dev func(d *model.PlanDuration) devShown) string {
	return planTermsTextSep(lang, p, dev, "\n")
}

// planTermsTextSep — то же, но devSep ставится перед строкой «Устройства»:
// на экране тарифа в боте её отделяем пустой строкой.
func planTermsTextSep(lang string, p *model.Plan, dev func(d *model.PlanDuration) devShown, devSep string) string {
	if dev == nil {
		dev = func(d *model.PlanDuration) devShown { return devShown{n: p.DeviceLimitFor(d)} }
	}
	type cond struct {
		months, traffic int
		devices         devShown
	}
	var conds []cond
	for _, d := range soldDurations(p) {
		conds = append(conds, cond{d.Months, p.TrafficGBFor(d), dev(d)})
	}
	if len(conds) == 0 {
		return ""
	}
	sameTraffic, sameDevices, anyDevices := true, true, false
	for _, c := range conds {
		if c.traffic != conds[0].traffic {
			sameTraffic = false
		}
		if c.devices != conds[0].devices {
			sameDevices = false
		}
		if c.devices.any() {
			anyDevices = true
		}
	}
	var b strings.Builder
	if sameTraffic {
		b.WriteString(i18n.T(lang, "buy.traffic", trafficValue(lang, p.Strategy, conds[0].traffic)))
	} else {
		parts := make([]string, 0, len(conds))
		for _, c := range conds {
			parts = append(parts, i18n.T(lang, "buy.per_months", c.months, trafficValue(lang, p.Strategy, c.traffic)))
		}
		b.WriteString(i18n.T(lang, "buy.traffic", strings.Join(parts, " · ")))
	}
	// Итог за срок — только там, где в срок укладывается больше одного
	// периода: иначе он повторял бы строку трафика.
	if p.Strategy != "NO_RESET" {
		sums := make([]string, 0, len(conds))
		multi := false
		for _, c := range conds {
			total := termTotal(lang, p.Strategy, c.months, c.traffic)
			if total == "" {
				total = i18n.T(lang, "trial.unlimited")
			} else if n, _ := model.TrafficPeriods(p.Strategy, c.months); n > 1 {
				multi = true
			}
			sums = append(sums, i18n.T(lang, "buy.per_months", c.months, total))
		}
		if line := i18n.T(lang, "buy.traffic_terms", strings.Join(sums, " · ")); multi && line != "" {
			b.WriteString("\n")
			b.WriteString(line)
		}
	}
	// Когда обнуляется счётчик — только если трафик где-то ограничен: у
	// безлимита сбрасывать нечего, а «на весь срок» уже сказано в строке.
	anyLimit := false
	for _, c := range conds {
		anyLimit = anyLimit || c.traffic > 0
	}
	if when := resetWhen(lang, p.Strategy); anyLimit && when != "" {
		if line := i18n.T(lang, "buy.reset", when); line != "" {
			b.WriteString("\n")
			b.WriteString(line)
		}
	}
	if anyDevices {
		b.WriteString(devSep)
		if sameDevices {
			b.WriteString(i18n.T(lang, "buy.devices", devicesValue(lang, conds[0].devices)))
		} else {
			parts := make([]string, 0, len(conds))
			for _, c := range conds {
				parts = append(parts, i18n.T(lang, "buy.per_months", c.months, devicesValue(lang, c.devices)))
			}
			b.WriteString(i18n.T(lang, "buy.devices", strings.Join(parts, " · ")))
		}
	}
	return b.String()
}

// trafficValue — «безлимит» или «N ГБ …» с периодом сброса трафика.
func trafficValue(lang, strategy string, gb int) string {
	if gb <= 0 {
		return i18n.T(lang, "trial.unlimited")
	}
	// Незнакомую строку панель считает MONTH (см. model.ValidStrategy) — здесь
	// то же самое; MONTH_ROLLING для покупателя — тот же «в месяц».
	key := "buy.tr_month"
	switch strategy {
	case "NO_RESET":
		key = "buy.tr_total"
	case "DAY":
		key = "buy.tr_day"
	case "WEEK":
		key = "buy.tr_week"
	}
	return i18n.T(lang, key, gb)
}

// soldDurations — сроки тарифа в месяцах, которые продаются (есть базовая цена).
func soldDurations(p *model.Plan) []*model.PlanDuration {
	var out []*model.PlanDuration
	for i := range p.Durations {
		if d := &p.Durations[i]; d.Months > 0 && d.Base != "" {
			out = append(out, d)
		}
	}
	return out
}

// termTotal — трафик за весь срок: лимит на период × число периодов в сроке;
// "" — безлимит.
func termTotal(lang, strategy string, months, gb int) string {
	n, approx := model.TrafficPeriods(strategy, months)
	if gb <= 0 || n <= 0 {
		return ""
	}
	if approx {
		return i18n.T(lang, "buy.tr_sum_approx", gb*n)
	}
	return i18n.T(lang, "buy.tr_sum", gb*n)
}

// planTrafficShown — трафик срочного тарифа для админки: лимит на период,
// а если у сроков он разный — по срокам.
func planTrafficShown(lang string, p *model.Plan) string {
	sold := soldDurations(p)
	if len(sold) == 0 {
		return trafficValue(lang, p.Strategy, p.TrafficGB)
	}
	parts := make([]string, 0, len(sold))
	same := true
	for _, d := range sold {
		gb := p.TrafficGBFor(d)
		same = same && gb == p.TrafficGBFor(sold[0])
		parts = append(parts, i18n.T(lang, "buy.per_months", d.Months, trafficValue(lang, p.Strategy, gb)))
	}
	if same {
		return trafficValue(lang, p.Strategy, p.TrafficGBFor(sold[0]))
	}
	return strings.Join(parts, " · ")
}

// resetWhen — когда панель обнуляет трафик по стратегии тарифа; "" — не
// обнуляет. Незнакомую строку панель считает MONTH — как и trafficValue.
func resetWhen(lang, strategy string) string {
	switch strategy {
	case "NO_RESET":
		return ""
	case "DAY":
		return i18n.T(lang, "buy.reset_day")
	case "WEEK":
		return i18n.T(lang, "buy.reset_week")
	case "MONTH_ROLLING":
		return i18n.T(lang, "buy.reset_rolling")
	}
	return i18n.T(lang, "buy.reset_month")
}

// devicesValue — лимит устройств срока; ничего не известно — «по умолчанию».
func devicesValue(lang string, v devShown) string {
	switch {
	case v.unlim:
		return i18n.T(lang, "buy.dev_unlim")
	case v.n == 1:
		// «до 1» звучит странно: одно устройство — так и пишем.
		return i18n.T(lang, "buy.dev_one")
	case v.n > 0:
		return i18n.T(lang, "buy.dev_n", v.n)
	}
	return i18n.T(lang, "buy.dev_default")
}

// onPlanView — карточка тарифа из списка витрины: plo:<код>. Тот же троттлинг
// и тот же единый отказ, что у ссылки: callback подделываем, а список — не
// допуск к скрытому.
func (a *App) onPlanView(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	if a.planLinkThrottled(chatID) || a.planLinkGlobalBlocked(ctx, chatID) {
		// Ответ тот же, что у обычного отказа. Молчание отличало бы
		// «кода не существует» (попытка считается) от «тариф закрыт» (не
		// считается) — и лимит сам становился оракулом существования тарифа.
		a.log.Warn("карточка тарифа: лимит попыток", "user", chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	// Кривой код — тот же единый отказ, а не витрина. Свои кнопки бот всегда
	// пишет корректно, так что сюда попадает только подделанный callback; а
	// расхождение ответа ДО лимита и ПОСЛЕ него давало читать сам счётчик:
	// пробуем код, потом шлём заведомо кривой — витрина значит «счётчик не
	// вырос», то есть пробный код существует. Все отказы обязаны быть
	// неотличимы, иначе лимит остаётся оракулом.
	if !model.ValidPlanCode(code) {
		a.planLinkFail(chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	p, err := a.planOrBase(ctx, code)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	// Тариф «по ссылке» с витрины открывается только свой: список — не
	// обладание ссылкой. Несуществующий код и чужой скрытый «по ссылке»
	// похожи на перебор — считаются в лимит.
	if p == nil || model.NormalizeAvailability(p.Availability) == model.PlanAvailLink && a.userPlanCode(ctx, chatID) != p.Code {
		a.planLinkFail(chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	// Существующий тариф, закрытый покупателю, — обычно устаревшая кнопка
	// витрины, а не перебор: отказ БЕЗ счётчика, иначе пять нажатий на старое
	// сообщение молча выключали бы все кнопки тарифов на окно троттлинга.
	if !p.Enabled || !planSellsAnything(p) || !a.planAccessibleFor(ctx, p, chatID) {
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	a.showPlanOfferView(ctx, chatID, p, offerView{backToList: true})
}

// onPlanBack — «Назад» с экрана способов оплаты: карточка тарифа, срок которого
// выбран. Тариф берётся из намерения покупки с теми же проверками, что у
// оплаты: устаревшая кнопка ведёт на витрину, а не в закрытый тариф.
func (a *App) onPlanBack(ctx context.Context, chatID int64) {
	s := a.saleOrAskPrice(ctx, chatID, false)
	if s == nil {
		return
	}
	p := s.Plan
	if p == nil {
		p = a.basePlanRow(ctx)
	}
	if p == nil {
		a.mu.Lock()
		p = basePlanFrom(a.botCfg, nil)
		a.mu.Unlock()
	}
	if p == nil {
		a.showPlans(ctx, chatID)
		return
	}
	var view offerView
	if m := a.getUI(chatID).lastOffer; m != nil && m.code == p.Code {
		view = m.view
	}
	a.showPlanOfferView(ctx, chatID, p, view)
}

// onPlanBuy — нажатие срока на экране тарифа: plb:<код>:<месяцы>.
//
// Callback-данные подделываемы, поэтому здесь тот же троттлинг, что у ссылки:
// без него plb был бы неметеным оракулом перебора коротких кодов (админ и
// импорт могут завести код в 3 символа, а не только неперебираемый
// сгенерированный).
func (a *App) onPlanBuy(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	if a.planLinkThrottled(chatID) || a.planLinkGlobalBlocked(ctx, chatID) {
		// См. onPlanView: единый ответ, иначе лимит выдаёт существование кода.
		a.log.Warn("кнопка тарифа: лимит попыток", "user", chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	code, rest, _ := strings.Cut(val, ":")
	moStr, key, hasKey := strings.Cut(rest, ":")
	mo, err := strconv.Atoi(moStr)
	if err != nil || mo <= 0 || !model.ValidPlanCode(code) || hasKey && !model.ValidPlanCode(key) {
		// См. onPlanView: единый отказ вместо витрины, иначе по нему читается
		// состояние счётчика, а по нему — существование пробного кода.
		a.planLinkFail(chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	p, perr := a.planOrBase(ctx, code)
	if perr != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	// Тариф «по ссылке» с перевыпущенной ссылкой — по кнопке с действующим
	// ключом, своему или открывшему ссылку: подделанный plb с кодом из старой
	// ссылки допуском не служит. Существующий код считается в лимит, как в
	// onPlanView.
	if !a.linkPlanGate(ctx, p, chatID, key) {
		a.planLinkFail(chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	// Вторая точка гейта: создание намерения. Кнопка могла пролежать в
	// переписке сколько угодно — тариф успели выключить, срок снять с продажи,
	// доступ отозвать. Неизвестный код — похоже на перебор, считается в лимит;
	// существующий, но закрытый тариф — устаревшая кнопка, отказ без счётчика
	// (см. onPlanView).
	if p == nil {
		a.planLinkFail(chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	d := p.Duration(mo)
	if !p.Enabled || !a.planAccessibleFor(ctx, p, chatID) || d == nil || d.Base == "" {
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.offer_gone"))
		return
	}
	if a.trialLockNotice(ctx, chatID) {
		return
	}
	if a.legalRequired(ctx, chatID) {
		a.getUI(chatID).pendingPlanOffer = &offerMemo{code: p.Code, view: offerView{linkKey: key}}
		a.askLegal(ctx, chatID)
		return
	}
	// Не записалось — дальше не идём: экран способов подписан ценами, и
	// показать его после несостоявшейся записи значит продать прошлый выбор.
	if err := a.setBuyIntent(ctx, chatID, p.Code, mo, a.saleBase(&sale{Plan: p, D: d, Months: mo})); err != nil {
		a.log.Warn("намерение покупки не сохранено", "err", err, "user", chatID)
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	a.showMethodsSale(ctx, chatID, &sale{Plan: p, D: d, Months: mo})
}

// planLinkGlobalBlocked — проверка глобального лимита с записью в журнал.
func (a *App) planLinkGlobalBlocked(ctx context.Context, chatID int64) bool {
	if !a.planLinkGlobalThrottled() {
		return false
	}
	a.payLogThrottled(ctx, "plan-link-global", "", "", chatID, "error",
		"перебор кодов тарифов по всему боту: открытие ссылок временно закрыто")
	return true
}

const popularTTL = 10 * time.Minute

// mostPopularPlan — самый покупаемый срок с кэшем на popularTTL. Ошибка не
// кэшируется.
func (a *App) mostPopularPlan(ctx context.Context) (months, total int) {
	a.popularMu.Lock()
	defer a.popularMu.Unlock()
	if !a.popularAt.IsZero() && time.Since(a.popularAt) < popularTTL {
		return a.popularMonths, a.popularTotal
	}
	m, t, err := a.store.MostPopularPlan(ctx)
	if err != nil {
		return 0, 0
	}
	a.popularMonths, a.popularTotal, a.popularAt = m, t, time.Now()
	return m, t
}
