package app

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"sort"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Редактор цен, лимитов и сквадов в карточке тарифа. Экраны общие для всех
// тарифов, включая «Базовый»: пишут они через те же плановые сеттеры, что и
// старые экраны («Цены и лимиты», Stars, ЮKassa, P2P, Сквады), поэтому две
// поверхности не спорят — под ними один путь записи.
//
// Сроки пока ограничены сеткой model.PlanMonths: витрина, фискализация и
// маппинги платёжек считают именно эти четыре срока; произвольные длительности
// приедут вместе с новой витриной.

// planEditHash — короткий отпечаток кода тарифа для callback'ов, куда сам код
// не влезает: у тумблера сквада внутри 36 символов UUID, а лимит Telegram — 64
// байта на всю строку. Код тумблер берёт из ui.planEdit, отпечаток же ловит
// нажатие на СТАРОМ сообщении, когда админ уже редактирует другой тариф:
// молча переключить сквад не тому тарифу — хуже, чем отказать.
func planEditHash(code string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(code))
	return fmt.Sprintf("%08x", h.Sum32())
}

// planForEdit читает тариф для экрана редактора; пустой код — «Базовый».
func (a *App) planForEdit(ctx context.Context, chatID int64, code string) *model.Plan {
	if code == "" {
		code = model.PlanCodeBase
	}
	p, err := a.planByCode(ctx, code)
	if err != nil || p == nil {
		a.planEditFailed(ctx, chatID, code, planGoneOr(err))
		return nil
	}
	return p
}

// showPlanPricing — коммерческий экран тарифа: сроки с ценами, валюта,
// стратегия, лимит устройств и сквады уровня тарифа.
func (a *App) showPlanPricing(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	p := a.planForEdit(ctx, chatID, code)
	if p == nil {
		return
	}
	a.getUI(chatID).planEdit = p.Code

	var rows [][]models.InlineKeyboardButton
	for _, mo := range planEditorMonths(p) {
		label := "—"
		if d := p.Duration(mo); d != nil && d.Base != "" {
			label = d.Base + curSuffix(curSymbol(p.Currency))
		}
		rows = append(rows, []models.InlineKeyboardButton{
			btn(i18n.T(lang, "plans.month_btn", mo, label), "pln:prm:"+strconv.Itoa(mo)+":"+p.Code),
		})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{
			btn(i18n.T(lang, "plans.btn_currency"), "pln:cur:"+p.Code),
			btn(i18n.T(lang, "plans.btn_traffic_reset"), "pln:str:"+p.Code),
		},
		[]models.InlineKeyboardButton{
			btn(i18n.T(lang, "plans.btn_devlimit"), "pln:dvl:"+p.Code),
			btn(i18n.T(lang, "plans.btn_plan_squads"), "pln:sqm:0:"+p.Code),
		},
		navBack(lang, "pln:open:"+p.Code),
	)

	cur := strings.TrimSpace(p.Currency)
	if cur == "" {
		cur = i18n.T(lang, "admin.none")
	}
	var devlim string
	if p.DeviceLimit > 0 {
		devlim = a.hwidOwnLabel(ctx, lang, p.DeviceLimit, p.ExtSquad)
	} else {
		devlim = a.hwidDefaultLabel(ctx, lang, p.ExtSquad)
	}
	squads := strconv.Itoa(len(p.IntSquads))
	if p.ExtSquad != "" {
		squads += " + 1"
	}
	if p.IsTraffic() {
		t := trafficTerms(p)
		gb := i18n.T(lang, "admin.none")
		if p.TrafficGB > 0 {
			gb = strconv.Itoa(p.TrafficGB) + " GB"
		}
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.tpr_title",
			planTitleHTML(lang, p), html.EscapeString(priceShown(lang, t.Price, p.Currency)), starsShown(lang, t.Stars),
			gb, devlim, squads, html.EscapeString(cur)),
			[][]models.InlineKeyboardButton{
				{btn(i18n.T(lang, "plans.btn_t_price"), "pln:tin:p:"+p.Code), btn(i18n.T(lang, "plans.btn_t_stars"), "pln:tin:s:"+p.Code)},
				{btn(i18n.T(lang, "plans.btn_t_gb"), "pln:tin:g:"+p.Code), btn(i18n.T(lang, "plans.btn_devlimit"), "pln:dvl:"+p.Code)},
				{btn(i18n.T(lang, "plans.btn_currency"), "pln:cur:"+p.Code), btn(i18n.T(lang, "plans.btn_plan_squads"), "pln:sqm:0:"+p.Code)},
				navBack(lang, "pln:open:"+p.Code),
			})
		return
	}
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.pr_title",
		planTitleHTML(lang, p), html.EscapeString(cur), html.EscapeString(planTrafficShown(lang, p)), devlim, squads), rows)
}

// showPlanMonth — экран одной длительности: цены по способам, трафик,
// устройства и сквады этого срока.
func (a *App) showPlanMonth(ctx context.Context, chatID int64, code string, mo int) {
	lang := a.lang(chatID)
	p := a.planForEdit(ctx, chatID, code)
	if p == nil {
		return
	}
	if p.IsTraffic() || !monthEditable(p, mo) {
		a.showPlanPricing(ctx, chatID, code)
		return
	}
	a.getUI(chatID).planEdit = p.Code
	d := p.Duration(mo)

	price := func(v string) string {
		if strings.TrimSpace(v) == "" {
			return "—"
		}
		// Валюту тоже вводит человек — экранируется вместе со значением.
		return html.EscapeString(v + curSuffix(curSymbol(p.Currency)))
	}
	base, p2p, yk := "", "", ""
	stars := 0
	traffic := i18n.T(lang, "plans.inherit_val", trafficValue(lang, p.Strategy, p.TrafficGB))
	devices := i18n.T(lang, "plans.inherit")
	squads := i18n.T(lang, "plans.inherit")
	if d != nil {
		base, p2p, yk, stars = d.Base, d.P2P, d.YooKassa, d.Stars
		if d.TrafficGB != nil {
			traffic = trafficValue(lang, p.Strategy, *d.TrafficGB)
		}
		if d.DeviceLimit != nil && *d.DeviceLimit > 0 {
			devices = strconv.Itoa(*d.DeviceLimit)
		}
		if d.IntSquads != nil || d.ExtSquad != nil {
			n := 0
			if d.IntSquads != nil {
				n = len(*d.IntSquads)
			}
			sq := strconv.Itoa(n)
			if d.ExtSquad != nil && *d.ExtSquad != "" {
				sq += " + 1"
			}
			squads = sq
		}
	}
	starsStr := "—"
	if stars > 0 {
		starsStr = strconv.Itoa(stars) + " ⭐"
	}

	// Отдельные цены есть только у трёх способов, и показываем их, только
	// если способ включён: иначе при включённых, скажем, Stars и ЮMoney экран
	// предлагал ЮKassa и перевод — и выглядело, будто ЮMoney подписана как
	// ЮKassa. Заданную цену выключенного способа не прячем: она вернётся вместе
	// со способом, и админ должен её видеть, чтобы стереть.
	moStr := strconv.Itoa(mo)
	in := func(kind string) string { return "pln:in:" + kind + ":" + moStr + ":" + p.Code }
	type field struct {
		label, value, kind string
		on, set            bool
	}
	fields := []field{
		{"plans.btn_stars_price", starsStr, "s", a.methodEnabled(model.PayMethodStars), stars > 0},
		{"plans.btn_p2p_price", price(p2p), "p", a.methodEnabled(model.PayMethodP2P), strings.TrimSpace(p2p) != ""},
		{"plans.btn_yk_price", price(yk), "y", a.methodEnabled(model.PayMethodYooKassa), strings.TrimSpace(yk) != ""},
	}
	var parts []string
	var priceBtns []models.InlineKeyboardButton
	for _, f := range fields {
		if !f.on && !f.set {
			continue
		}
		part := i18n.T(lang, f.label) + ": " + f.value
		if !f.on {
			part += i18n.T(lang, "plans.method_off")
		}
		parts = append(parts, part)
		priceBtns = append(priceBtns, btn(i18n.T(lang, f.label), in(f.kind)))
	}
	var extra string
	if users := a.baseMethodsFor(lang, d); len(users) > 0 {
		extra += i18n.T(lang, "plans.base_users", strings.Join(users, ", ")) + "\n"
	}
	if len(parts) > 0 {
		// По строке на способ: с пометкой «способ выключен» в одну строку
		// на телефоне не помещалось.
		extra += strings.Join(parts, "\n") + "\n"
	}

	rows := [][]models.InlineKeyboardButton{{btn(i18n.T(lang, "plans.btn_base_price"), in("b"))}}
	// Кнопки цен — по две в ряд, как было: базовая открывает первый ряд.
	for _, b := range priceBtns {
		if last := len(rows) - 1; len(rows[last]) < 2 {
			rows[last] = append(rows[last], b)
			continue
		}
		rows = append(rows, []models.InlineKeyboardButton{b})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_traffic"), in("t")),
			btn(i18n.T(lang, "plans.btn_devices"), in("d"))})
	if d != nil && d.TrafficGB != nil {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_traffic_inherit"), "pln:tcl:"+moStr+":"+p.Code)})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_month_squads"), "pln:sqm:"+moStr+":"+p.Code)},
		navBack(lang, "pln:pr:"+p.Code),
	)
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.prm_title",
		planTitleHTML(lang, p), mo, price(base), extra,
		traffic, devices, squads), rows)
}

// baseMethodsFor — включённые способы, которые продают срок по базовой цене:
// у перевода и ЮKassa своя цена срока перекрывает базовую, остальные
// (ЮMoney, CryptoBot, Platega, Heleket) берут её всегда. Баланс — всегда
// последним: оплата с баланса работает и при выключенном пополнении. Stars
// продаются своей ценой, Tribute — ценой своей подписки, поэтому их тут нет.
func (a *App) baseMethodsFor(lang string, d *model.PlanDuration) []string {
	var out []string
	for _, m := range payMethodOrder {
		switch m {
		case model.PayMethodStars, model.PayMethodTribute:
			continue
		case model.PayMethodP2P:
			if d != nil && strings.TrimSpace(d.P2P) != "" {
				continue
			}
		case model.PayMethodYooKassa:
			if d != nil && strings.TrimSpace(d.YooKassa) != "" {
				continue
			}
		}
		if !a.methodEnabled(m) {
			continue
		}
		if m == model.PayMethodP2P {
			out = append(out, i18n.T(lang, "plans.m_p2p"))
			continue
		}
		out = append(out, methodLabel(m))
	}
	return append(out, i18n.T(lang, "plans.m_balance"))
}

// monthAllowed ограничивает НОВЫЕ сроки редактора текущей сеткой: витрина,
// фискализация и маппинги платёжек считают ровно эти четыре срока.
func monthAllowed(mo int) bool {
	for _, m := range model.PlanMonths {
		if m == mo {
			return true
		}
	}
	return false
}

// monthEditable — срок доступен в редакторе: стандартная сетка ИЛИ срок, уже
// существующий у тарифа. Второе — про легаси-месяцы (импорт, старые версии):
// перенос сетки в тариф сохраняет их, по ним продлеваются автосписания, и
// редактор обязан уметь их показать и поправить.
func monthEditable(p *model.Plan, mo int) bool {
	return monthAllowed(mo) || (p != nil && p.Duration(mo) != nil)
}

// planEditorMonths — сроки для экрана тарифа: стандартная четвёрка плюс
// легаси-месяцы, уже существующие у тарифа.
func planEditorMonths(p *model.Plan) []int {
	out := append([]int(nil), model.PlanMonths...)
	for i := range p.Durations {
		mo := p.Durations[i].Months
		if mo > 0 && !monthAllowed(mo) {
			out = append(out, mo)
		}
	}
	sort.Ints(out)
	return out
}

// planPriceInputs — какое поле спрашивает какой ввод.
var planPriceInputs = map[string]struct {
	input string
	key   string
}{
	"b": {"baseprice", "plans.ask_base_price"},
	"p": {"price", "plans.ask_p2p_price"},
	"y": {"ykprice", "plans.ask_yk_price"},
	"s": {"starprice", "plans.ask_stars_price"},
	"t": {"traffic_gb", "pricing.ask_traffic_gb"},
	"d": {"device_per", "pricing.ask_devices"},
}

// askPlanPriceInput взводит ввод значения для длительности тарифа.
func (a *App) askPlanPriceInput(ctx context.Context, chatID int64, kind string, mo int, code string) {
	spec, ok := planPriceInputs[kind]
	if !ok || code == "" {
		a.showPlanPricing(ctx, chatID, code)
		return
	}
	p := a.planForEdit(ctx, chatID, code)
	if p == nil {
		return
	}
	if p.IsTraffic() || !monthEditable(p, mo) {
		a.showPlanPricing(ctx, chatID, code)
		return
	}
	ui := a.getUI(chatID)
	// Незакрытые ожидания текста других экранов перехватили бы ответ раньше
	// (см. askPlanText) — снимаем их и здесь.
	ui.welcomeAwait = ""
	ui.awaitEmojiFor = ""
	ui.awaitTopUp = false
	ui.rejectReq = 0
	ui.adminInput = spec.input
	ui.priceMonths = mo
	ui.planCode = code
	a.askInput(ctx, chatID, i18n.T(a.lang(chatID), spec.key, mo), "pln:prm:"+strconv.Itoa(mo)+":"+code)
}

// askPlanValue взводит ввод значения уровня тарифа (валюта, лимит устройств).
func (a *App) askPlanValue(ctx context.Context, chatID int64, code, input, key string) {
	a.askPlanValueTo(ctx, chatID, code, input, key, "pln:pr:"+code)
}

// askPlanValueTo — askPlanValue с возвратом на экран back.
func (a *App) askPlanValueTo(ctx context.Context, chatID int64, code, input, key, back string) {
	if code == "" {
		a.showPlansAdmin(ctx, chatID, a.plansPage(chatID))
		return
	}
	ui := a.getUI(chatID)
	ui.welcomeAwait = ""
	ui.awaitEmojiFor = ""
	ui.awaitTopUp = false
	ui.rejectReq = 0
	ui.adminInput = input
	ui.priceMonths = 0
	ui.planCode = code
	a.askInput(ctx, chatID, i18n.T(a.lang(chatID), key), back)
}

// errPlanPriceInvalid — цена не разобрана как число.
var errPlanPriceInvalid = errors.New("цена не число")

// planInputFailed сообщает админу, что правка цены не применилась.
func (a *App) planInputFailed(ctx context.Context, chatID int64, err error) {
	lang := a.lang(chatID)
	if err == nil {
		return
	}
	if errors.Is(err, errPlanGone) {
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.gone"))
		return
	}
	if errors.Is(err, errPlanPriceInvalid) {
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.price_invalid"))
		return
	}
	if errors.Is(err, errPlanCurrencyInvalid) {
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.currency_invalid"))
		return
	}
	a.log.Warn("цена тарифа не сохранена", "err", err)
	a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
}

// afterPlanPriceEdit возвращает админа на экран, с которого он правил: правка
// без контекста тарифа (старые prc:-кнопки, быстрая настройка) ведёт в
// редактор цен «Базового», иначе — на экран редактора того же тарифа.
func (a *App) afterPlanPriceEdit(ctx context.Context, chatID int64, code string, mo int) {
	switch {
	case code == "":
		a.showPlanPricing(ctx, chatID, model.PlanCodeBase)
	case mo > 0:
		a.showPlanMonth(ctx, chatID, code, mo)
	default:
		a.showPlanPricing(ctx, chatID, code)
	}
}

// showPlanSquadEditor — сквады тарифа (mo == 0) или переопределение
// длительности (mo > 0): списки из панели, отметки — текущий выбор тарифа.
func (a *App) showPlanSquadEditor(ctx context.Context, chatID int64, code string, mo int) {
	lang := a.lang(chatID)
	p := a.planForEdit(ctx, chatID, code)
	if p == nil {
		return
	}
	if mo != 0 && !monthEditable(p, mo) {
		a.showPlanPricing(ctx, chatID, code)
		return
	}
	a.getUI(chatID).planEdit = p.Code

	back := "pln:pr:" + p.Code
	if mo > 0 {
		back = "pln:prm:" + strconv.Itoa(mo) + ":" + p.Code
	}
	panel := a.panelClient()
	if panel == nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "squads.no_panel"),
			[][]models.InlineKeyboardButton{navBack(lang, back)})
		return
	}
	intSquads, err := panel.ListSquads(ctx)
	if err != nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "squads.err", err.Error()),
			[][]models.InlineKeyboardButton{navBack(lang, back)})
		return
	}
	extSquads, _ := panel.ListExternalSquads(ctx)
	live := panel.LiveSquads(ctx)

	// Текущий выбор: у длительности — её переопределение (пусто = наследует
	// уровень тарифа), у тарифа — его собственный набор.
	var selInt []string
	selExt := ""
	inherited := false
	if mo == 0 {
		selInt, selExt = p.IntSquads, p.ExtSquad
	} else if d := p.Duration(mo); d != nil && (d.IntSquads != nil || d.ExtSquad != nil) {
		if d.IntSquads != nil {
			selInt = *d.IntSquads
		}
		if d.ExtSquad != nil {
			selExt = *d.ExtSquad
		}
	} else {
		inherited = true
	}

	h := planEditHash(p.Code)
	moStr := strconv.Itoa(mo)
	rows, gone := squadPickRows(lang, live, intSquads, extSquads, squadPick{
		selInt: selInt,
		selExt: selExt,
		intCB:  func(u string) string { return "plq:i:" + moStr + ":" + h + ":" + u },
		extCB:  func(u string) string { return "plq:e:" + moStr + ":" + h + ":" + u },
	})
	if mo > 0 {
		rows = append(rows, []models.InlineKeyboardButton{
			btn(i18n.T(lang, "pricing.sq_clear"), "pln:sqc:"+moStr+":"+p.Code),
		})
	}
	rows = append(rows, navBack(lang, back))

	title := i18n.T(lang, "plans.sq_plan_title", planTitleHTML(lang, p))
	if mo > 0 {
		state := i18n.T(lang, "plans.sq_override")
		if inherited {
			state = i18n.T(lang, "plans.sq_inherited")
		}
		title = i18n.T(lang, "plans.sq_month_title", planTitleHTML(lang, p), mo, state)
	}
	a.sendPayKB(ctx, chatID, title+goneSquadsHint(lang, gone), rows)
}

// onPlanSquadToggle — нажатие тумблера сквада: plq:<i|e>:<mo>:<hash>:<uuid>.
// Код тарифа берётся из состояния экрана, отпечаток защищает от нажатия на
// старом сообщении, когда админ уже редактирует другой тариф.
func (a *App) onPlanSquadToggle(ctx context.Context, chatID int64, val string) {
	// Нажатие тумблера — уход с экрана ввода: взведённый вопрос снимается, как
	// при любой другой навигации по тарифам.
	a.forgetPlanInput(chatID)
	parts := strings.SplitN(val, ":", 4)
	if len(parts) != 4 {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		return
	}
	kind, moStr, h, uuid := parts[0], parts[1], parts[2], parts[3]
	mo, parseErr := strconv.Atoi(moStr)
	code := a.getUI(chatID).planEdit
	if parseErr != nil || mo < 0 || uuid == "" || (kind != "i" && kind != "e" && kind != "a") ||
		(kind == "a" && mo != 0) || code == "" || planEditHash(code) != h {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "plans.sq_stale"))
		return
	}
	// Сквады доп-подписки живут вне сетки цен: пишутся через editPlan, как и
	// режим опции, и не переводят «Базовый» на ведение редактором.
	if kind == "a" {
		err := a.togglePlanAddSubSquad(ctx, code, uuid)
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.planEditFailed(ctx, chatID, code, err)
			return
		}
		a.showPlanAddSubSquads(ctx, chatID, code)
		return
	}
	// Месяц из callback-данных не принимается на веру: подделанный или
	// оставшийся от прежней сетки месяц завёл бы длительность-призрак.
	if mo != 0 {
		p, err := a.planByCode(ctx, code)
		if err != nil || p == nil || !monthEditable(p, mo) {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.sendHome(ctx, chatID, i18n.T(a.lang(chatID), "plans.sq_stale"))
			return
		}
	}
	err := a.togglePlanSquad(ctx, code, mo, uuid, kind == "e")
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.planInputFailed(ctx, chatID, err)
		return
	}
	a.showPlanSquadEditor(ctx, chatID, code, mo)
}

// html_ — короткий алиас экранирования для экранов тарифов: значения вводит
// человек, а экраны уходят с разметкой.
// showPlanStrategy — трафик и сброс срочного тарифа: период сброса, трафик
// тарифа на период и что из этого выходит за каждый срок.
func (a *App) showPlanStrategy(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	p := a.planForEdit(ctx, chatID, code)
	if p == nil {
		return
	}
	if p.IsTraffic() {
		a.showPlanPricing(ctx, chatID, code)
		return
	}
	a.getUI(chatID).planEdit = p.Code
	var terms []string
	for _, d := range soldDurations(p) {
		gb := p.TrafficGBFor(d)
		line := i18n.T(lang, "buy.per_months", d.Months, trafficValue(lang, p.Strategy, gb))
		// Итог — только если в срок входит больше одного периода, как на витрине.
		if n, _ := model.TrafficPeriods(p.Strategy, d.Months); n > 1 {
			if total := termTotal(lang, p.Strategy, d.Months, gb); total != "" {
				line += i18n.T(lang, "plans.trs_total", total)
			}
		}
		if d.TrafficGB != nil {
			line += i18n.T(lang, "plans.trs_own")
		}
		terms = append(terms, "• "+html.EscapeString(line))
	}
	block := ""
	if len(terms) > 0 {
		block = i18n.T(lang, "plans.trs_terms", strings.Join(terms, "\n"))
	}
	var rows [][]models.InlineKeyboardButton
	for _, st := range []string{"MONTH", "MONTH_ROLLING", "WEEK", "DAY", "NO_RESET"} {
		icon := resetIcons[st]
		if st == p.Strategy {
			icon = "✅"
		}
		label := icon + " " + resetName(lang, st)
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "pln:sts:"+st+":"+p.Code)})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_plan_gb"), "pln:tgb:"+p.Code)},
		navBack(lang, "pln:pr:"+p.Code))
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.trs_title", planTitleHTML(lang, p),
		html.EscapeString(resetName(lang, p.Strategy)), html.EscapeString(trafficValue(lang, p.Strategy, p.TrafficGB)), block), rows)
}
