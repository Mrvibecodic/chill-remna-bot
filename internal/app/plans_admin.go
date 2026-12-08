package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Админка тарифов: список, карточка, оформление (имя, описание, значок,
// порядок, включённость), дублирование, создание и удаление.
//
// ПОЧЕМУ ЗДЕСЬ НЕТ ЦЕН. «Базовый» пока ведомый от сетки цен в конфиге, и
// признак plans.from_config в этих экранах не снимается намеренно: цены всё ещё
// правит старый экран цен, а со снятым признаком его правка перестала бы
// доезжать до тарифа — админ поменял бы цену, а тариф остался бы с прежней,
// молча. Разворот синхронизации имеет смысл только вместе с переездом правки
// цен внутрь карточки: тогда у сетки в конфиге остаётся ровно один автор.
//
// Оформление правится уже сейчас: синхронизация его не перезаписывает
// (basePlanFrom сохраняет имя, описание, значок, порядок, режим доступности и
// включённость существующего тарифа), поэтому откат на предыдущий образ и его
// пересборка «Базового» из конфига эти поля не теряют.

// errStorageUnavailable — база недоступна. Отдельная ошибка, а не пустой
// результат: пустой список тарифов предложил бы админу создать заново то, что
// уже существует.
var errStorageUnavailable = errors.New("хранилище недоступно")

// plansPageSize — тарифов на страницу списка. Тариф — сущность, которую админ
// создаёт руками, десятками они не заводятся; страница нужна только чтобы
// клавиатура не выросла за пределы допустимого.
const plansPageSize = 8

// planCodeLen — длина кода, который бот генерирует новому тарифу. Код уходит в
// ссылку на скрытый тариф, поэтому он должен быть неперебираемым: 12 символов
// алфавита ниже дают около 57 бит — запас на порядки при любом мыслимом числе
// попыток.
const planCodeLen = 12

// planCodeAlphabet — алфавит кода: без гласных и без похожих начертаний, чтобы
// код нельзя было спутать при чтении с экрана и чтобы в нём не сложилось слово.
const planCodeAlphabet = "23456789bcdfghjkmnpqrstvwxz"

// newPlanCode генерирует код тарифа.
//
// Ошибку возвращает, а не глотает: тихий фолбэк на предсказуемый код сделал бы
// перебираемой ссылку на скрытый тариф, а это ровно то, от чего код и защищает.
//
// Остаток от деления брать нельзя: 256 на 27 не делится, и первые тринадцать
// символов алфавита выпадали бы чаще остальных. Лишние значения отбрасываем.
func newPlanCode() (string, error) { return newCode(planCodeLen) }

func newCode(n int) (string, error) {
	// Наибольшее кратное длине алфавита; всё, что выше, отбрасывается.
	limit := 256 - 256%len(planCodeAlphabet)
	out := make([]byte, 0, n)
	buf := make([]byte, n)
	for len(out) < n {
		if _, err := rand.Read(buf); err != nil {
			return "", err
		}
		for _, b := range buf {
			if int(b) >= limit {
				continue
			}
			out = append(out, planCodeAlphabet[int(b)%len(planCodeAlphabet)])
			if len(out) == n {
				break
			}
		}
	}
	return string(out), nil
}

// Границы длины полей оформления. Имя уезжает в снимок условий сделки, а он
// лежит в каждой строке платежей, счетов, заявок и автосписаний — длинное имя
// раздувает их все. Описание ограничено тем, что подпись под баннером у
// Telegram кончается на 1024 символах: тариф с описанием на четыре тысячи
// символов сделал бы карточку неотправляемой, то есть неисправимой.
const (
	planNameMaxLen = 64
	planDescMaxLen = 300
	planIconMaxLen = 8
)

// planList читает тарифы для экрана. Ошибка отдаётся вызывающему: показать
// пустой список вместо недоступного хранилища значило бы предложить админу
// создать тариф заново поверх существующих.
func (a *App) planList(ctx context.Context) ([]model.Plan, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errStorageUnavailable
	}
	return st.ListPlans(ctx)
}

func (a *App) planByCode(ctx context.Context, code string) (*model.Plan, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errStorageUnavailable
	}
	return st.GetPlan(ctx, code)
}

// planOrBase — тариф по коду; «Базовый» без строки собирается из сетки цен.
// Строки у него может не быть только после сбоя стартовой синхронизации, а
// продаёт его всё равно сетка — отказывать «тариф не найден» нельзя.
func (a *App) planOrBase(ctx context.Context, code string) (*model.Plan, error) {
	p, err := a.planByCode(ctx, code)
	if err != nil || p != nil || code != model.PlanCodeBase {
		return p, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return basePlanFrom(a.botCfg, nil), nil
}

// savePlan пишет тариф. Вызывать ТОЛЬКО под a.plansMu (см. editPlan): запись
// идёт целой строкой, поэтому «прочитал → изменил → записал» без замка теряет
// чужую правку — например, цену, которую синхронизация только что привезла из
// конфига.
func (a *App) savePlan(ctx context.Context, p *model.Plan) error {
	st := a.storeRef()
	if st == nil {
		return errStorageUnavailable
	}
	if err := st.SavePlan(ctx, p); err != nil {
		return err
	}
	// «Базовый» держится в памяти процесса: снимок условий сделки снимается под
	// замком конфига, и ходить оттуда в базу нельзя. Без этого переименованный
	// тариф попадал бы в снимок под старым именем до перезапуска.
	if p.Code == model.PlanCodeBase {
		a.rememberBasePlan(p)
	}
	return nil
}

// errPlanGone — тарифа нет: его удалили, пока экран висел в переписке.
var errPlanGone = errors.New("тариф не найден")

// editPlan выполняет «прочитать тариф → изменить → записать» под замком
// тарифов. Замок здесь не про две горутины админки (обработчик апдейтов один),
// а про синхронизацию «Базового» от сетки цен: её запускает и фоновая проверка
// обновлений, и заявка обычного покупателя на перевод. Без замка правка,
// начатая до синхронизации, записывала бы поверх неё старые цены.
func (a *App) editPlan(ctx context.Context, code string, apply func(*model.Plan) error) (*model.Plan, error) {
	if code == "" {
		return nil, errPlanGone
	}
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	p, err := a.planByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errPlanGone
	}
	if err := apply(p); err != nil {
		return nil, err
	}
	if err := a.savePlan(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// planEditFailed сообщает админу, почему правка не применилась. Ошибку
// хранилища в чат не отдаём (в тексте драйвера хост, база и пользователь), но и
// молчать нельзя: молчаливый возврат в карточку читается как «сохранено».
func (a *App) planEditFailed(ctx context.Context, chatID int64, code string, err error) {
	lang := a.lang(chatID)
	if errors.Is(err, errPlanGone) {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.gone"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	a.log.Warn("тариф не сохранён", "err", err, "plan", code)
	a.sendPayKB(ctx, chatID, i18n.T(lang, "err.storage"),
		[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
}

func (a *App) showPlansAdmin(ctx context.Context, chatID int64, page int) {
	lang := a.lang(chatID)
	plans, err := a.planList(ctx)
	if err != nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "err.storage"),
			[][]models.InlineKeyboardButton{navBack(lang, "menu:payplans")})
		return
	}
	if page < 0 {
		page = 0
	}
	pages := (len(plans) + plansPageSize - 1) / plansPageSize
	if pages == 0 {
		pages = 1
	}
	if page >= pages {
		page = pages - 1
	}
	a.getUI(chatID).plansPage = page
	from := page * plansPageSize
	to := min(from+plansPageSize, len(plans))

	var rows [][]models.InlineKeyboardButton
	for _, p := range plans[from:to] {
		rows = append(rows, []models.InlineKeyboardButton{
			btn(planListLabel(lang, &p), "pln:open:"+p.Code),
		})
	}
	if nav := paginationRow("pln:page:", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_new"), "pln:new"), btn(i18n.T(lang, "plans.btn_import"), "pln:imp")},
		navBack(lang, "menu:payplans"),
	)
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.title", len(plans), page+1, pages), rows)
}

// planListLabel — подпись тарифа в списке: состояние, значок, имя и сколько
// длительностей продаётся.
func planListLabel(lang string, p *model.Plan) string {
	mark := "❌"
	if p.Enabled {
		mark = "✅"
	}
	name := planTitle(lang, p)
	if p.IsTraffic() {
		return mark + " " + name + " · " + i18n.T(lang, "plans.traffic_short", len(trafficTerms(p).Packs))
	}
	return mark + " " + name + " · " + i18n.T(lang, "plans.durations_short", planDurationsOnSale(p))
}

// planTitle — имя тарифа со значком, как есть. Годится для подписи кнопки:
// подписи Telegram принимает обычным текстом. Для текста сообщения нужен
// planTitleHTML — сообщения уходят с разметкой.
//
// Имя может быть пустым (тариф только что создан) — тогда вместо пустоты
// показываем код: пустая кнопка нажимается, но не читается.
func planTitle(lang string, p *model.Plan) string {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = i18n.T(lang, "plans.unnamed", p.Code)
	}
	if icon := strings.TrimSpace(p.Icon); icon != "" {
		return icon + " " + name
	}
	return name
}

// planTitleHTML — то же имя, но экранированное.
//
// Имя и значок вводит человек, а экраны бота уходят с parse_mode=HTML: имя вида
// «Тариф <VIP>» Telegram считает неизвестным тегом и отвечает ошибкой, то есть
// карточка не отправляется вообще. Выбраться из этого нельзя — кнопка «Имя»
// живёт только в этой карточке.
func planTitleHTML(lang string, p *model.Plan) string {
	return html.EscapeString(planTitle(lang, p))
}

func (a *App) showPlanCard(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	p, err := a.planByCode(ctx, code)
	if err != nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "err.storage"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}
	if p == nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.gone"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:list")})
		return
	}

	state := i18n.T(lang, "plans.off")
	toggleLabel := i18n.T(lang, "plans.btn_enable")
	if p.Enabled {
		state = i18n.T(lang, "plans.on")
		toggleLabel = i18n.T(lang, "plans.btn_disable")
	}
	desc := strings.TrimSpace(p.Description)
	if desc == "" {
		desc = i18n.T(lang, "admin.none")
	}
	// Экранируется всё, что человек когда-либо вводил руками: не только имя и
	// описание, но и валюта со стратегией внутри строк лимитов и сроков.
	// Незакрытый тег где угодно в тексте — это отказ Telegram отправить
	// сообщение, то есть карточка, из которой уже не выбраться.
	limits := html.EscapeString(a.planLimitsLine(ctx, lang, p))
	var body string
	if t := trafficTerms(p); p.IsTraffic() {
		body = i18n.T(lang, "plans.card_traffic", planTitleHTML(lang, p), p.Code, state, p.Order, html.EscapeString(desc), limits,
			html.EscapeString(priceShown(lang, t.Price, p.Currency)), starsShown(lang, t.Stars), len(t.Packs), refLine(lang, t))
	} else {
		body = i18n.T(lang, "plans.card", planTitleHTML(lang, p), p.Code, state, p.Order, html.EscapeString(desc), limits,
			html.EscapeString(planDurationsLine(lang, p)))
	}
	// Выключенный тариф или тариф без цены ни одного срока витрина не
	// показывает — говорим об этом прямо, иначе он выглядел бы продающимся.
	if !p.Enabled || !planSellsAnything(p) {
		idle := "plans.note_idle"
		if p.IsTraffic() {
			idle = "plans.note_idle_traffic"
		}
		body += i18n.T(lang, idle)
	}

	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "plans.btn_pricing"), "pln:pr:"+p.Code), btn(toggleLabel, "pln:toggle:"+p.Code)},
		{btn(i18n.T(lang, "plans.btn_avail", availModeName(lang, p.Availability)), "pln:av:"+p.Code)},
		{btn(i18n.T(lang, "plans.btn_addsub", addSubModeName(lang, p.AddSub)), "pln:as:"+p.Code)},
		{btn(i18n.T(lang, "plans.btn_name"), "pln:name:"+p.Code), btn(i18n.T(lang, "plans.btn_desc"), "pln:desc:"+p.Code)},
		{btn(i18n.T(lang, "plans.btn_icon"), "pln:icon:"+p.Code), btn(i18n.T(lang, "plans.btn_up"), "pln:up:"+p.Code),
			btn(i18n.T(lang, "plans.btn_down"), "pln:down:"+p.Code)},
		{btn(i18n.T(lang, "plans.btn_dup"), "pln:dup:"+p.Code), btn(i18n.T(lang, "plans.btn_export"), "pln:exp:"+p.Code)},
	}
	if p.IsTraffic() {
		rows = slices.Insert(rows, 1,
			[]models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_packs", len(trafficTerms(p).Packs)), "pln:pk:"+p.Code)},
			[]models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_ref"), "pln:rf:"+p.Code)})
	}
	// «Базовый» удалить нельзя: он мост к старой сетке цен, по которой продаёт
	// предыдущий образ бота после откатa, и единственный тариф, который бот
	// сейчас действительно продаёт.
	if p.Code != model.PlanCodeBase {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_del"), "pln:del:"+p.Code)})
	}
	rows = append(rows, navBack(lang, "pln:list"))
	a.sendPayKB(ctx, chatID, body, rows)
}

// planLimitsLine — лимиты тарифа одной строкой.
func (a *App) planLimitsLine(ctx context.Context, lang string, p *model.Plan) string {
	traffic := planTrafficShown(lang, p)
	if p.IsTraffic() {
		traffic = i18n.T(lang, "trial.unlimited")
		if p.TrafficGB > 0 {
			traffic = strconv.Itoa(p.TrafficGB) + " GB"
		}
	}
	var devices string
	if p.DeviceLimit > 0 {
		devices = a.hwidOwnLabel(ctx, lang, p.DeviceLimit, p.ExtSquad)
	} else {
		devices = a.hwidDefaultLabel(ctx, lang, p.ExtSquad)
	}
	squads := strconv.Itoa(len(p.IntSquads))
	if p.ExtSquad != "" {
		squads += " + 1"
	}
	strategy := resetName(lang, p.Strategy)
	return i18n.T(lang, "plans.limits", traffic, devices, strategy, squads)
}

// planDurationsLine — что и по какой цене продаёт тариф.
func planDurationsLine(lang string, p *model.Plan) string {
	if len(p.Durations) == 0 {
		return i18n.T(lang, "plans.no_durations")
	}
	var parts []string
	for i := range p.Durations {
		d := &p.Durations[i]
		term := strconv.Itoa(d.Months) + i18n.T(lang, "plans.mo")
		if d.Months == 0 && d.Days > 0 {
			term = strconv.Itoa(d.Days) + i18n.T(lang, "plans.d")
		}
		price := strings.TrimSpace(d.Base)
		if price == "" {
			price = "—"
		} else {
			price += curSuffix(curSymbol(p.Currency))
		}
		parts = append(parts, term+" — "+price)
	}
	return strings.Join(parts, " · ")
}

func (a *App) onPlansAdmin(ctx context.Context, chatID int64, val string) {
	action, arg, _ := strings.Cut(val, ":")
	lang := a.lang(chatID)
	// Любое нажатие, кроме вопроса о поле, означает, что предыдущий вопрос
	// брошен. Иначе взведённое ожидание ввода живёт вечно: админ нажал «Имя»,
	// ушёл с экрана — и любой текст, присланный боту через час, молча
	// переименовывает тариф.
	switch action {
	case "name", "desc", "icon", "tin", "pka", "pki":
	case "impok":
		// Подтверждение импорта потребляет разобранный файл — сброс состояния
		// здесь стёр бы его раньше времени.
	default:
		a.forgetPlanInput(chatID)
	}
	switch action {
	case "", "list":
		a.showPlansAdmin(ctx, chatID, a.plansPage(chatID))
	case "page":
		page, _ := strconv.Atoi(arg)
		a.showPlansAdmin(ctx, chatID, page)
	case "open":
		a.showPlanCard(ctx, chatID, arg)
	case "toggle":
		a.togglePlan(ctx, chatID, arg)
	case "up":
		a.movePlan(ctx, chatID, arg, -1)
	case "down":
		a.movePlan(ctx, chatID, arg, 1)
	case "name":
		a.askPlanText(ctx, chatID, arg, "plan_name", "plans.ask_name")
	case "desc":
		a.askPlanText(ctx, chatID, arg, "plan_desc", "plans.ask_desc")
	case "icon":
		a.askPlanText(ctx, chatID, arg, "plan_icon", "plans.ask_icon")
	case "new":
		a.showPlanKindChoice(ctx, chatID)
	case "newk":
		kind := ""
		if arg == "r" {
			kind = model.PlanKindTraffic
		}
		a.createPlan(ctx, chatID, nil, kind)
	case "dup":
		src, err := a.planByCode(ctx, arg)
		if err != nil || src == nil {
			err = planGoneOr(err)
			setTelegramAuditError(ctx, err)
			a.planEditFailed(ctx, chatID, arg, err)
			return
		}
		a.createPlan(ctx, chatID, src, src.Kind)
	case "del":
		p, err := a.planByCode(ctx, arg)
		if err != nil || p == nil {
			a.planEditFailed(ctx, chatID, arg, planGoneOr(err))
			return
		}
		// Про действующих подписчиков говорим главное: удаление тарифа никого не
		// понижает, потому что проданные условия зафиксированы снимком сделки и
		// от справочника не зависят. Но число живущих на тарифе показываем:
		// продажи идут по тарифам, и админ должен видеть, у скольких людей
		// пропадёт продление (showRenew ответит «тарифа больше нет») и встанет
		// автосписание. Ноль не печатаем — он читался бы как разрешение, а
		// снимков нет у купивших во время отката.
		text := i18n.T(lang, "plans.del_confirm", planTitleHTML(lang, p))
		if n := a.usersOnPlan(ctx, p.Code); n > 0 {
			text += "\n\n" + i18n.T(lang, "plans.del_subs_note", n)
		}
		if p.IsTraffic() {
			text += "\n\n" + i18n.T(lang, "plans.del_traffic_note")
		}
		if model.NormalizeAvailability(p.Availability) == model.PlanAvailList {
			if list, lerr := a.planAccessList(ctx, p.Code); lerr == nil && len(list) > 0 {
				text += "\n\n" + i18n.T(lang, "plans.del_list_note", len(list))
			}
		}
		a.sendPayKB(ctx, chatID, text,
			[][]models.InlineKeyboardButton{
				{btn(i18n.T(lang, "plans.btn_del_yes"), "pln:delyes:"+p.Code)},
				navBack(lang, "pln:open:"+p.Code),
			})
	case "delyes":
		a.deletePlan(ctx, chatID, arg)
	case "pr":
		a.showPlanPricing(ctx, chatID, arg)
	case "prm":
		moStr, code, _ := strings.Cut(arg, ":")
		mo, _ := strconv.Atoi(moStr)
		a.showPlanMonth(ctx, chatID, code, mo)
	case "in":
		kind, rest, _ := strings.Cut(arg, ":")
		moStr, code, _ := strings.Cut(rest, ":")
		mo, _ := strconv.Atoi(moStr)
		a.askPlanPriceInput(ctx, chatID, kind, mo, code)
	case "cur":
		a.askPlanValue(ctx, chatID, arg, "currency", "plans.ask_currency")
	case "dvl":
		a.askPlanValue(ctx, chatID, arg, "device_limit", "plans.ask_devlimit")
	case "str":
		a.showPlanStrategy(ctx, chatID, arg)
	case "sts":
		strat, code, _ := strings.Cut(arg, ":")
		err := a.setPlanStrategy(ctx, code, strat)
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.showPlanStrategy(ctx, chatID, code)
	case "tgb":
		a.askPlanValueTo(ctx, chatID, arg, "plan_traffic_gb", "plans.ask_plan_gb", "pln:str:"+arg)
	case "tcl":
		moStr, code, _ := strings.Cut(arg, ":")
		mo, _ := strconv.Atoi(moStr)
		if err := a.inheritPlanTraffic(ctx, code, mo); err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.showPlanMonth(ctx, chatID, code, mo)
	case "sqm":
		moStr, code, _ := strings.Cut(arg, ":")
		mo, _ := strconv.Atoi(moStr)
		a.showPlanSquadEditor(ctx, chatID, code, mo)
	case "sqc":
		moStr, code, _ := strings.Cut(arg, ":")
		mo, _ := strconv.Atoi(moStr)
		if mo <= 0 {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.showPlanSquadEditor(ctx, chatID, code, mo)
			return
		}
		err := a.clearPlanSquadOverride(ctx, code, mo)
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.planInputFailed(ctx, chatID, err)
			return
		}
		a.showPlanSquadEditor(ctx, chatID, code, mo)
	case "av":
		a.showPlanAvail(ctx, chatID, arg)
	case "avm":
		a.onPlanAvailMode(ctx, chatID, arg, false)
	case "avmc":
		a.onPlanAvailMode(ctx, chatID, arg, true)
	case "avrk":
		a.askPlanLinkRegen(ctx, chatID, arg)
	case "avrkc":
		a.regenPlanLink(ctx, chatID, arg)
	case "avls":
		a.showPlanAccessList(ctx, chatID, arg)
	case "avla":
		a.askPlanAccess(ctx, chatID, arg)
	case "avlx":
		a.onPlanAccessRemove(ctx, chatID, arg)
	case "as":
		a.showPlanAddSub(ctx, chatID, arg)
	case "asm":
		mode, code, _ := strings.Cut(arg, ":")
		a.setPlanAddSubMode(ctx, chatID, code, mode)
	case "asn":
		a.askPlanTextTo(ctx, chatID, arg, "plan_addsub_name", "plans.ask_addsub_name", "pln:as:"+arg)
	case "asd":
		a.askPlanTextTo(ctx, chatID, arg, "plan_addsub_desc", "plans.ask_addsub_desc", "pln:as:"+arg)
	case "ast":
		a.askPlanTextTo(ctx, chatID, arg, "plan_addsub_gb", "plans.ask_addsub_gb", "pln:as:"+arg)
	case "asq":
		a.showPlanAddSubSquads(ctx, chatID, arg)
	case "asqc":
		err := a.clearPlanAddSubSquads(ctx, arg)
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.planEditFailed(ctx, chatID, arg, err)
			return
		}
		a.showPlanAddSubSquads(ctx, chatID, arg)
	case "tin":
		field, code, _ := strings.Cut(arg, ":")
		a.askTrafficInput(ctx, chatID, field, code)
	case "pk":
		a.showPlanPacks(ctx, chatID, arg)
	case "rf":
		a.showPlanRef(ctx, chatID, arg)
	case "rft":
		k, code, _ := strings.Cut(arg, ":")
		a.setPlanRefTo(ctx, chatID, code, k)
	case "pka":
		a.askPackAdd(ctx, chatID, arg)
	case "pke":
		id, code, _ := strings.Cut(arg, ":")
		a.showPlanPack(ctx, chatID, code, id)
	case "pki":
		field, rest, _ := strings.Cut(arg, ":")
		id, code, _ := strings.Cut(rest, ":")
		a.askPackInput(ctx, chatID, field, id, code)
	case "pkx":
		id, code, _ := strings.Cut(arg, ":")
		a.askPackDelete(ctx, chatID, code, id)
	case "pkxy":
		id, code, _ := strings.Cut(arg, ":")
		a.deletePack(ctx, chatID, code, id)
	case "asr":
		a.showAddSubReset(ctx, chatID, arg)
	case "asrs":
		strat, code, _ := strings.Cut(arg, ":")
		a.setAddSubReset(ctx, chatID, code, strat)
	case "exp":
		a.exportPlan(ctx, chatID, arg)
	case "imp":
		a.askPlanImport(ctx, chatID)
	case "impok":
		a.applyPlanImport(ctx, chatID, arg)
	default:
		// Неизвестное действие домена — это кнопка, добавленная без маршрута.
		// Показать список честнее, чем не ответить ничем.
		a.showPlansAdmin(ctx, chatID, a.plansPage(chatID))
	}
}

// planGoneOr отличает «тариф удалили» от «база недоступна»: сообщения разные, и
// путать их нельзя — в первом случае админу нечего ждать, во втором есть.
func planGoneOr(err error) error {
	if err != nil {
		return err
	}
	return errPlanGone
}

// plansPage — страница списка, на которой админ был последний раз. Номер
// страницы не в callback'ах намеренно: он нужен и после правки, и после
// удаления, и на кнопке «назад» из карточки — протаскивать его через каждую
// кнопку значило бы удлинять callback-данные ради того же результата.
func (a *App) plansPage(chatID int64) int {
	return a.getUI(chatID).plansPage
}

// forgetPlanInput снимает ожидание ввода поля тарифа — и оформления, и
// коммерческого. Коммерческие ключи общие со старыми экранами, и снимать их
// при навигации по тарифам обязательно: иначе вопрос «введите цену», брошенный
// в карточке тарифа, дождался бы любого текста и записал его не туда.
func (a *App) forgetPlanInput(chatID int64) {
	ui := a.getUI(chatID)
	switch ui.adminInput {
	case "plan_name", "plan_desc", "plan_icon", "plan_access",
		"plan_addsub_name", "plan_addsub_desc", "plan_addsub_gb",
		"plan_t_price", "plan_t_stars", "plan_t_gb", "plan_t_refgb",
		"plan_pk_add", "plan_pk_gb", "plan_pk_price", "plan_pk_stars",
		"baseprice", "price", "ykprice", "starprice",
		"traffic_gb", "plan_traffic_gb", "device_per", "device_limit", "currency",
		"trb_plid", "trb_plurl":
		ui.adminInput = ""
		ui.inputBack = ""
		ui.priceMonths = 0
	}
	ui.planCode = ""
	ui.planPack = ""
	// Навигация по тарифам снимает и ожидание файла импорта: иначе документ,
	// присланный через час по другому поводу, молча становился бы тарифом.
	ui.awaitPlanImport = false
	ui.planImport = nil
}

// askPlanText спрашивает текстовое поле тарифа. Код тарифа запоминается в
// состоянии экрана: в callback-данные ответа его не положить, а держать «тот
// тариф, что открыт» было бы неверно — админ может открыть другой, пока ждём
// ввод.
func (a *App) askPlanText(ctx context.Context, chatID int64, code, input, key string) {
	a.askPlanTextTo(ctx, chatID, code, input, key, "pln:open:"+code)
}

// askPlanTextTo — то же с явной кнопкой «назад»: вопрос списка допущенных
// возвращает на экран доступности, а не в карточку.
func (a *App) askPlanTextTo(ctx context.Context, chatID int64, code, input, key, back string) {
	if code == "" {
		a.showPlansAdmin(ctx, chatID, a.plansPage(chatID))
		return
	}
	ui := a.getUI(chatID)
	// Незакрытые ожидания текста с ДРУГИХ экранов перехватывают сообщение раньше
	// (handleMessage смотрит их до adminInput), и ответ на этот вопрос уходил бы
	// в приветственный баннер, в эмодзи или в причину отказа по заявке. Админ,
	// нажавший «Имя», спрашивается именно об имени — прежние вопросы сняты.
	ui.welcomeAwait = ""
	ui.awaitEmojiFor = ""
	ui.awaitTopUp = false
	ui.rejectReq = 0
	ui.adminInput = input
	ui.planCode = code
	a.askInput(ctx, chatID, i18n.T(a.lang(chatID), key), back)
}

// planFieldLimit — граница длины поля и ключ сообщения о её нарушении.
func planFieldLimit(field string) int {
	switch field {
	case "plan_name", "plan_addsub_name":
		return planNameMaxLen
	case "plan_desc", "plan_addsub_desc":
		return planDescMaxLen
	default:
		return planIconMaxLen
	}
}

// applyPlanText принимает введённое значение поля тарифа.
//
// Слишком длинное значение НЕ обрезается: обрезка молча меняет то, что человек
// ввёл, а имя тарифа он увидит только в списке, где оно и так укорочено. Лучше
// сказать про границу и оставить прежнее значение.
func (a *App) applyPlanText(ctx context.Context, chatID int64, field, text string) {
	ui := a.getUI(chatID)
	code := ui.planCode
	ui.adminInput = ""
	ui.planCode = ""
	lang := a.lang(chatID)

	v := strings.TrimSpace(text)
	// Имя и значок идут в подписи кнопок, где перевод строки ломает вид, поэтому
	// от них берём одну строку (firstLine сам обрезает пробелы). Описания
	// многострочными быть могут.
	if field != "plan_desc" && field != "plan_addsub_desc" {
		v = firstLine(v)
	}
	if limit := planFieldLimit(field); len([]rune(v)) > limit {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.too_long", limit),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:open:"+code)})
		return
	}
	// Имя стереть нельзя ни пустой строкой, ни прочерком: безымянный тариф в
	// витрине читается как сбой бота. Молча возвращать карточку тоже нельзя —
	// это выглядело бы как «сохранено».
	if field == "plan_name" && (v == "" || v == "-") {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.name_required"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:open:"+code)})
		return
	}

	_, err := a.editPlan(ctx, code, func(p *model.Plan) error {
		applyPlanTextValue(p, field, v)
		return nil
	})
	if err != nil {
		a.planEditFailed(ctx, chatID, code, err)
		return
	}
	if field == "plan_addsub_name" || field == "plan_addsub_desc" {
		a.showPlanAddSub(ctx, chatID, code)
		return
	}
	a.showPlanCard(ctx, chatID, code)
}

func applyPlanTextValue(p *model.Plan, field, value string) {
	if field == "plan_name" {
		p.Name = value
		return
	}
	if value == "" {
		return
	}
	if value == "-" {
		value = ""
	}
	switch field {
	case "plan_desc":
		p.Description = value
	case "plan_icon":
		p.Icon = value
	case "plan_addsub_name":
		p.AddSubName = value
	case "plan_addsub_desc":
		p.AddSubDesc = value
	}
}

func (a *App) editPlanEnabled(ctx context.Context, code string, desired *bool) error {
	// Тариф без продаваемого срока включать нельзя: витрина его не покажет, а
	// в списке он стоял бы с ✅, как продающийся. Срок без базовой цены не в
	// счёт — он снят с продажи. Ровно поэтому новый тариф и создаётся
	// выключенным — здесь тот же запрет с другой стороны.
	_, err := a.editPlan(ctx, code, func(p *model.Plan) error {
		next := !p.Enabled
		if desired != nil {
			next = *desired
		}
		if next && p.IsTraffic() && !trafficPlanSells(p) {
			return errPlanNoTraffic
		}
		if next && !p.IsTraffic() && planDurationsOnSale(p) == 0 {
			// Отказ возвращается ошибкой, а не флагом: тогда строка тарифа не
			// перезаписывается вообще — незачем трогать базу, чтобы ничего не
			// изменить.
			return errPlanNoDurations
		}
		p.Enabled = next
		return nil
	})
	return err
}

func (a *App) togglePlan(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	err := a.editPlanEnabled(ctx, code, nil)
	setTelegramAuditError(ctx, err)
	if errors.Is(err, errPlanNoTraffic) {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.enable_empty_traffic"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:open:"+code)})
		return
	}
	if errors.Is(err, errPlanNoDurations) {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.enable_empty"),
			[][]models.InlineKeyboardButton{navBack(lang, "pln:open:"+code)})
		return
	}
	if err != nil {
		a.planEditFailed(ctx, chatID, code, err)
		return
	}
	a.showPlanCard(ctx, chatID, code)
}

// movePlan переставляет тариф в порядке витрины.
//
// Номера переписываются подряд по всему списку, а не переставляются у двух
// соседей. Причина в том, что номера не обязаны быть различными: миграция и
// импорт оставляют нули, а при равных номерах порядок доопределяется кодом
// тарифа — и «поменять местами номера» с таким списком либо не делает ничего,
// либо перебрасывает тариф через несколько позиций сразу. Подряд идущие номера
// заодно чинят список, в котором номера уже разъехались.
func (a *App) movePlan(ctx context.Context, chatID int64, code string, delta int) {
	err := a.movePlanCore(ctx, code, delta)
	if errors.Is(err, errPlanMovePartial) {
		setTelegramAuditStatus(ctx, telegramAuditPartial)
	} else {
		setTelegramAuditError(ctx, err)
	}
	if errors.Is(err, errPlanMoveEdge) {
		lang := a.lang(chatID)
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.move_edge"), [][]models.InlineKeyboardButton{navBack(lang, "pln:open:"+code)})
		return
	}
	if err != nil {
		a.planEditFailed(ctx, chatID, code, err)
		return
	}
	a.showPlansAdmin(ctx, chatID, a.plansPage(chatID))
}

var errPlanMoveEdge = errors.New("plan at edge")
var errPlanMovePartial = errors.New("plan order partially saved")

func (a *App) movePlanCore(ctx context.Context, code string, delta int) error {
	if delta != -1 && delta != 1 {
		return errors.New("invalid direction")
	}
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	plans, err := a.planList(ctx)
	if err != nil {
		return err
	}
	idx := -1
	for i := range plans {
		if plans[i].Code == code {
			idx = i
			break
		}
	}
	other := idx + delta
	if idx < 0 || other < 0 || other >= len(plans) {
		if idx < 0 {
			return errPlanGone
		}
		// Крайний тариф: в базу не пишем ничего, но и молчать нельзя — экран
		// остался бы прежним, и кнопка выглядела бы сломанной.
		return errPlanMoveEdge
	}
	plans[idx], plans[other] = plans[other], plans[idx]

	saved := false
	for i := range plans {
		if plans[i].Order == i {
			continue
		}
		plans[i].Order = i
		if err := a.savePlan(ctx, &plans[i]); err != nil {
			if saved {
				return errors.Join(errPlanMovePartial, err)
			}
			return err
		}
		saved = true
	}
	return nil
}

// createPlan заводит новый тариф. src != nil — это дублирование: копия
// повторяет условия источника, но получает свой код и своё имя.
//
// Новый тариф всегда выключён: включённый тариф с незаполненными ценами — это
// либо пустая витрина, либо продажа по пустой цене.
func (a *App) createPlan(ctx context.Context, chatID int64, src *model.Plan, kind string) {
	lang := a.lang(chatID)
	code, err := a.createPlanCore(ctx, lang, src, kind)
	setTelegramAuditError(ctx, err)
	if errors.Is(err, errPlanCodeTaken) {
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.code_failed"))
		return
	}
	if err != nil {
		a.log.Warn("тариф не создан", "err", err)
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	a.showPlanCard(ctx, chatID, code)
}

func (a *App) createPlanCore(ctx context.Context, lang string, src *model.Plan, kind string) (string, error) {
	code, err := newPlanCode()
	if err != nil {
		return "", err
	}
	p := &model.Plan{Code: code, Availability: model.PlanAvailAll}
	if src != nil {
		cp := *src
		p = &cp
		p.Code = code
		// Ключ ссылки у копии свой (по умолчанию — её код): иначе копия
		// открывалась бы ссылкой источника.
		p.LinkKey = ""
		p.CreatedAt = ""
		p.UpdatedAt = ""
		// Имя копии складывается из имени источника, и подрезать надо именно
		// имя источника, а не готовую строку: иначе у длинного имени пометка
		// «копия» отрезалась бы, и копия становилась неотличима от источника в
		// списке — различить их можно было бы только по коду в карточке.
		room := planNameMaxLen - len([]rune(i18n.T(lang, "plans.copy_name", "")))
		if room < 1 {
			room = 1
		}
		p.Name = clampRunes(i18n.T(lang, "plans.copy_name", clampRunes(strings.TrimSpace(src.Name), room)), planNameMaxLen)
		p.IntSquads = append([]string(nil), src.IntSquads...)
		p.Durations = clonePlanDurations(src.Durations)
		p.Traffic = model.ClonePlanTraffic(src.Traffic)
	} else {
		p.Name = i18n.T(lang, "plans.new_name")
		p.Currency = a.pricing().Currency
		if kind == model.PlanKindTraffic {
			p.Kind = model.PlanKindTraffic
			p.Traffic = &model.PlanTraffic{}
		}
	}
	p.Enabled = false
	// Копия «Базового» ведомой не наследуется: пересобирается из конфига ровно
	// один тариф, и это тариф с кодом base.
	p.FromConfig = false

	// Проверка занятости кода, номер в конце списка и запись — под общим замком
	// тарифов: между ними нельзя пускать ни синхронизацию «Базового», ни
	// соседнее создание.
	err = func() error {
		a.plansMu.Lock()
		defer a.plansMu.Unlock()
		// Совпадение кода на таком алфавите практически невозможно, но занятый
		// код перезаписал бы чужой тариф — поэтому проверяем.
		exists, err := a.planByCode(ctx, code)
		if err != nil {
			return err
		}
		if exists != nil {
			return errPlanCodeTaken
		}
		// В конец списка: новый тариф не должен вытеснять действующий с первой
		// строки витрины. Не прочитали список — не создаём: тариф, встающий
		// первым, увели бы покупателей с действующего.
		order, err := a.nextPlanOrder(ctx)
		if err != nil {
			return err
		}
		p.Order = order
		return a.savePlan(ctx, p)
	}()
	if err != nil {
		return "", err
	}
	return code, nil
}

// errPlanCodeTaken — сгенерированный код уже занят.
var errPlanCodeTaken = errors.New("код тарифа занят")

var errPlanNoTraffic = errors.New("у трафик-тарифа нет трафика или цены")

// errPlanNoDurations — у тарифа нет срока с ценой, включать нечего.
var errPlanNoDurations = errors.New("у тарифа нет длительностей")

// clampRunes подрезает строку по числу символов, а не байтов: в имени тарифа
// кириллица и эмодзи — норма.
func clampRunes(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return strings.TrimSpace(string(r[:limit]))
}

// clonePlanDurations копирует длительности вместе с тем, на что смотрят
// указатели переопределений: иначе правка копии меняла бы лимиты источника.
func clonePlanDurations(src []model.PlanDuration) []model.PlanDuration {
	if len(src) == 0 {
		return nil
	}
	out := make([]model.PlanDuration, len(src))
	for i, d := range src {
		out[i] = d
		if d.TrafficGB != nil {
			v := *d.TrafficGB
			out[i].TrafficGB = &v
		}
		if d.DeviceLimit != nil {
			v := *d.DeviceLimit
			out[i].DeviceLimit = &v
		}
		if d.IntSquads != nil {
			v := append([]string(nil), *d.IntSquads...)
			out[i].IntSquads = &v
		}
		if d.ExtSquad != nil {
			v := *d.ExtSquad
			out[i].ExtSquad = &v
		}
	}
	return out
}

// nextPlanOrder — номер в конце списка.
func (a *App) nextPlanOrder(ctx context.Context) (int, error) {
	plans, err := a.planList(ctx)
	if err != nil {
		return 0, err
	}
	next := 0
	for i := range plans {
		if plans[i].Order >= next {
			next = plans[i].Order + 1
		}
	}
	return next, nil
}

func (a *App) deletePlan(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	// «Базовый» не удаляется ни кнопкой, ни прямым callback'ом из старого
	// сообщения: без него бот теряет мост к сетке цен в конфиге.
	if code == model.PlanCodeBase {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.showPlanCard(ctx, chatID, code)
		return
	}
	err := a.deletePlanCore(ctx, code, "")
	setTelegramAuditError(ctx, err)
	if err != nil {
		a.log.Warn("тариф не удалён", "err", err, "plan", code)
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	a.showPlansAdmin(ctx, chatID, a.plansPage(chatID))
}

// errPlanChanged — тариф изменился после того, как администратор подтвердил
// удаление (например, импорт заменил его тарифом с тем же кодом).
var errPlanChanged = errors.New("plan changed")

// planVersion — отпечаток тарифа целиком: им удаление в вебе сверяет, что
// удаляется тот самый тариф, который админ видел в предпросмотре.
func planVersion(p *model.Plan) string {
	b, err := json.Marshal(p)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}

// deletePlanCore удаляет тариф под замком тарифов — тем же, что у правок:
// иначе правка, прочитавшая тариф до удаления, записала бы его обратно.
// expect — версия из предпросмотра ("" — не сверять: кнопка в Telegram
// ведёт на тариф по коду).
func (a *App) deletePlanCore(ctx context.Context, code, expect string) error {
	if code == "" || code == model.PlanCodeBase {
		return errors.New("invalid plan")
	}
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	st := a.storeRef()
	if st == nil {
		return errStorageUnavailable
	}
	if expect != "" {
		p, err := st.GetPlan(ctx, code)
		if err != nil {
			return err
		}
		if p == nil {
			return errPlanGone
		}
		if planVersion(p) != expect {
			return errPlanChanged
		}
	}
	return st.DeletePlan(ctx, code)
}
