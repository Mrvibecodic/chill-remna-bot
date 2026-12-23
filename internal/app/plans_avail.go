package app

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// errPlanNotList — тариф больше не в режиме «по списку»: выдавать допуск
// некуда, экран устарел.
var errPlanNotList = errors.New("тариф не в режиме «по списку»")
var errPlanAccessConfirmation = errors.New("plan access change requires confirmation")

// Экран «Доступность» карточки тарифа: режим + список допущенных.
//
// Режим — оформление тарифа, а не коммерция: правится через editPlan и НЕ
// снимает from_config (пересборка «Базового» из конфига режим сохраняет,
// см. basePlanFrom). Список допущенных живёт в отдельной таблице и правится
// немедленно, по одной записи — без черновика, чтобы выдача из карточки
// пользователя не гонялась с этим экраном за строку тарифа.

// planAccessPageSize — записей списка допущенных на страницу.
const planAccessPageSize = 8

// availModes — порядок режимов на экране.
var availModes = []string{
	model.PlanAvailAll, model.PlanAvailNew, model.PlanAvailExisting,
	model.PlanAvailList, model.PlanAvailLink,
}

var availModeIcons = map[string]string{
	model.PlanAvailAll:      "🌍",
	model.PlanAvailNew:      "🆕",
	model.PlanAvailExisting: "👤",
	model.PlanAvailList:     "🎟",
	model.PlanAvailLink:     "🔗",
}

// availModeName — короткое имя режима.
func availModeName(lang, mode string) string {
	return i18n.T(lang, "plans.av_"+model.NormalizeAvailability(mode))
}

// showPlanAvail — экран режима доступности.
func (a *App) showPlanAvail(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	p, err := a.planByCode(ctx, code)
	if err != nil || p == nil {
		a.planEditFailed(ctx, chatID, code, planGoneOr(err))
		return
	}
	mode := model.NormalizeAvailability(p.Availability)

	var b strings.Builder
	b.WriteString(i18n.T(lang, "plans.avail_title", planTitleHTML(lang, p), availModeName(lang, mode)))
	b.WriteString("\n\n")
	b.WriteString(i18n.T(lang, "plans.avd_"+mode))
	switch mode {
	case model.PlanAvailList:
		n := 0
		if list, lerr := a.planAccessList(ctx, code); lerr == nil {
			n = len(list)
		}
		b.WriteString("\n\n")
		b.WriteString(i18n.T(lang, "plans.avail_count", n))
	case model.PlanAvailLink:
		if planLinkGuessable(p) {
			b.WriteString("\n\n")
			b.WriteString(i18n.T(lang, "plans.avail_link_weak"))
		}
		if link := a.planLink(ctx, p); link != "" {
			b.WriteString("\n\n")
			b.WriteString(i18n.T(lang, "plans.avail_link_line", link))
			// Ссылку на тариф раздают покупателям — экран остаётся открытым.
			ctx = withKeepCopy(ctx)
		}
	}

	var rows [][]models.InlineKeyboardButton
	for _, m := range availModes {
		label := availModeIcons[m] + " " + availModeName(lang, m)
		if m == mode {
			label = "✅ " + label
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "pln:avm:"+m+":"+code)})
	}
	if mode == model.PlanAvailList {
		rows = append(rows, []models.InlineKeyboardButton{
			btn(i18n.T(lang, "plans.btn_access_list"), "pln:avls:0:"+code),
			btn(i18n.T(lang, "plans.btn_access_add"), "pln:avla:"+code),
		})
	}
	if mode == model.PlanAvailLink {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_link_regen"), "pln:avrk:"+code)})
	}
	rows = append(rows, navBack(lang, "pln:open:"+code))
	a.sendPayKB(ctx, chatID, b.String(), rows)
}

// planLinkGuessable — ссылку можно угадать: её ключ — код тарифа, а код
// известен всем («base») или короче сгенерированного (задан вручную).
func planLinkGuessable(p *model.Plan) bool {
	return p != nil && p.LinkKey == "" && (p.Code == model.PlanCodeBase || len(p.Code) < planCodeLen)
}

// askPlanLinkRegen — подтверждение перевыпуска ссылки: pln:avrk:<код>.
func (a *App) askPlanLinkRegen(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	p, err := a.planByCode(ctx, code)
	if err != nil || p == nil {
		a.planEditFailed(ctx, chatID, code, planGoneOr(err))
		return
	}
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.link_regen_confirm", planTitleHTML(lang, p)),
		[][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "plans.btn_link_regen_yes"), "pln:avrkc:"+code)},
			navBack(lang, "pln:av:"+code),
		})
}

// regenPlanLink — перевыпуск ссылки: pln:avrkc:<код>. Новый ключ, старая
// ссылка (с кодом или прежним ключом) больше не открывает тариф. Код, подписки,
// продления и список допущенных не меняются.
func (a *App) regenPlanLink(ctx context.Context, chatID int64, code string) {
	lang := a.lang(chatID)
	err := a.regenPlanLinkCore(ctx, code)
	setTelegramAuditError(ctx, err)
	if errors.Is(err, errPlanLinkKey) {
		a.sendHome(ctx, chatID, i18n.T(lang, "plans.code_failed"))
		return
	}
	if err != nil {
		a.planEditFailed(ctx, chatID, code, err)
		return
	}
	a.showPlanAvail(ctx, chatID, code)
}

// errPlanLinkKey — не удалось получить случайный ключ ссылки.
var errPlanLinkKey = errors.New("ключ ссылки тарифа не сгенерирован")

// regenPlanLinkCore — общий перевыпуск ссылки бота и веба.
func (a *App) regenPlanLinkCore(ctx context.Context, code string) error {
	key, err := newPlanCode()
	if err != nil {
		a.log.Warn("ключ ссылки тарифа не сгенерирован", "err", err)
		return errPlanLinkKey
	}
	if _, err := a.editPlan(ctx, code, func(p *model.Plan) error {
		p.LinkKey = key
		return nil
	}); err != nil {
		return err
	}
	a.forgetLinkPlan(code)
	a.log.Info("ссылка на тариф перевыпущена", "plan", code)
	return nil
}

// planAccessList — список допущенных тарифа из хранилища.
func (a *App) planAccessList(ctx context.Context, code string) ([]model.PlanAccess, error) {
	st := a.storeRef()
	if st == nil {
		return nil, errStorageUnavailable
	}
	return st.ListPlanAccess(ctx, code)
}

// onPlanAvailMode — выбор режима: pln:avm:<режим>:<код>.
//
// Уход с режима «по списку» ЧИСТИТ список допущенных — иначе у публичного
// тарифа копятся «мусорные» разрешения, молча оживающие при возврате режима.
// Непустой список чистится только через подтверждение (avmc).
func (a *App) onPlanAvailMode(ctx context.Context, chatID int64, arg string, confirmed bool) {
	lang := a.lang(chatID)
	mode, code, _ := strings.Cut(arg, ":")
	count, err := a.changePlanAvailability(ctx, code, mode, confirmed)
	switch {
	case errors.Is(err, errPlanAccessConfirmation):
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.avail_clear_confirm", count, availModeName(lang, mode)),
			[][]models.InlineKeyboardButton{
				{btn(i18n.T(lang, "plans.btn_avail_clear_yes"), "pln:avmc:"+mode+":"+code)},
				navBack(lang, "pln:av:"+code),
			})
	case errors.Is(err, model.ErrPlanChangePartial):
		setTelegramAuditStatus(ctx, telegramAuditPartial)
		a.noticeThen(ctx, chatID, i18n.T(lang, "plans.avail_partial"), func() { a.showPlanAvail(ctx, chatID, code) })
	case err != nil:
		setTelegramAuditError(ctx, err)
		a.planEditFailed(ctx, chatID, code, err)
	default:
		setTelegramAuditStatus(ctx, telegramAuditOK)
		a.showPlanAvail(ctx, chatID, code)
	}
}

// Hold the same lock as list edits from the confirmation check to the last
// write so a newly added entry cannot be cleared without confirmation.
func (a *App) changePlanAvailability(ctx context.Context, code, mode string, confirmed bool) (int, error) {
	if !slices.Contains(availModes, mode) {
		return 0, errors.New("invalid mode")
	}
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	p, err := a.planByCode(ctx, code)
	if err != nil || p == nil {
		return 0, planGoneOr(err)
	}
	cur := model.NormalizeAvailability(p.Availability)
	if mode == cur {
		return 0, nil
	}
	st := a.storeRef()
	if st == nil {
		return 0, errStorageUnavailable
	}
	leavingList := cur == model.PlanAvailList
	if leavingList && !confirmed {
		list, err := st.ListPlanAccess(ctx, code)
		if err != nil {
			return 0, err
		}
		if len(list) > 0 {
			return len(list), errPlanAccessConfirmation
		}
	}
	// Список чистится ДО смены режима: не очистили — режим прежний, и повтор
	// снова дойдёт до очистки. В обратном порядке повтор видел бы уже новый
	// режим и молча оставлял бы список, который оживёт при возврате режима.
	if leavingList {
		if err := st.ClearPlanAccess(ctx, code); err != nil {
			a.log.Warn("список допущенных не очищен, режим не изменён", "err", err, "plan", code)
			return 0, err
		}
	}
	p.Availability = mode
	if err := a.savePlan(ctx, p); err != nil {
		if leavingList {
			// Список уже пуст, а режим прежний: повтор без подтверждения
			// доведёт смену режима.
			return 0, errors.Join(model.ErrPlanChangePartial, err)
		}
		return 0, err
	}
	return 0, nil
}

// grantPlanAccessChecked выдаёт допуск под plansMu, убедившись, что тариф
// существует и всё ещё в режиме «по списку» (экран мог устареть, режим —
// смениться между отрисовкой и нажатием).
func (a *App) grantPlanAccessChecked(ctx context.Context, code string, tgID int64, email string) error {
	a.plansMu.Lock()
	defer a.plansMu.Unlock()
	p, err := a.planByCode(ctx, code)
	if err != nil {
		return err
	}
	if p == nil {
		return errPlanGone
	}
	if model.NormalizeAvailability(p.Availability) != model.PlanAvailList {
		return errPlanNotList
	}
	st := a.storeRef()
	if st == nil {
		return errStorageUnavailable
	}
	return st.GrantPlanAccess(ctx, code, tgID, email)
}

// showPlanAccessList — постраничный список допущенных: pln:avls:<стр>:<код>.
// Нажатие на запись удаляет её; в callback уходит fnv-отпечаток записи —
// сама запись (почта до 254 знаков) в 64 байта callback'а не помещается.
func (a *App) showPlanAccessList(ctx context.Context, chatID int64, arg string) {
	lang := a.lang(chatID)
	pageStr, code, _ := strings.Cut(arg, ":")
	page, _ := strconv.Atoi(pageStr)
	list, err := a.planAccessList(ctx, code)
	if err != nil {
		a.planEditFailed(ctx, chatID, code, err)
		return
	}
	if len(list) == 0 {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.access_empty"),
			[][]models.InlineKeyboardButton{
				{btn(i18n.T(lang, "plans.btn_access_add"), "pln:avla:"+code)},
				navBack(lang, "pln:av:"+code),
			})
		return
	}
	pages := (len(list) + planAccessPageSize - 1) / planAccessPageSize
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	from := page * planAccessPageSize
	to := min(from+planAccessPageSize, len(list))

	var rows [][]models.InlineKeyboardButton
	for _, e := range list[from:to] {
		rows = append(rows, []models.InlineKeyboardButton{
			btn("🗑 "+a.planAccessLabel(ctx, &e), "pln:avlx:"+planEditHash(planAccessKeyOf(&e))+":"+strconv.Itoa(page)+":"+code),
		})
	}
	if pages > 1 {
		var nav []models.InlineKeyboardButton
		if page > 0 {
			nav = append(nav, btn(i18n.T(lang, "btn.prev"), "pln:avls:"+strconv.Itoa(page-1)+":"+code))
		}
		if page < pages-1 {
			nav = append(nav, btn(i18n.T(lang, "btn.next"), "pln:avls:"+strconv.Itoa(page+1)+":"+code))
		}
		rows = append(rows, nav)
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "plans.btn_access_add"), "pln:avla:"+code)},
		navBack(lang, "pln:av:"+code),
	)
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.access_title", len(list), page+1, pages), rows)
}

// planAccessKeyOf — канонический ключ записи для отпечатка в callback.
func planAccessKeyOf(e *model.PlanAccess) string {
	if e.Email != "" {
		return "em:" + e.Email
	}
	return "tg:" + strconv.FormatInt(e.TelegramID, 10)
}

// planAccessLabel — подпись записи: для Telegram — имя, как в карточках
// пользователей; для почты — сама почта. Подпись кнопки идёт как есть, без
// HTML-экранирования.
func (a *App) planAccessLabel(ctx context.Context, e *model.PlanAccess) string {
	if e.Email != "" {
		return "✉️ " + e.Email
	}
	return "👤 " + a.userLabelByID(ctx, e.TelegramID)
}

// onPlanAccessRemove — удаление записи: pln:avlx:<отпечаток>:<стр>:<код>.
// Страница едет в callback'е, чтобы чистка длинного списка не сбрасывала
// админа на первую страницу после каждого нажатия.
func (a *App) onPlanAccessRemove(ctx context.Context, chatID int64, arg string) {
	hash, rest, _ := strings.Cut(arg, ":")
	pageStr, code, _ := strings.Cut(rest, ":")
	if hash == "" || !model.ValidPlanCode(code) {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.planEditFailed(ctx, chatID, code, errPlanGone)
		return
	}
	list, err := a.planAccessList(ctx, code)
	if err != nil {
		setTelegramAuditError(ctx, err)
		a.planEditFailed(ctx, chatID, code, err)
		return
	}
	for i := range list {
		if planEditHash(planAccessKeyOf(&list[i])) != hash {
			continue
		}
		if err := a.revokePlanAccessChecked(ctx, code, list[i].TelegramID, list[i].Email); err != nil {
			setTelegramAuditError(ctx, err)
			a.planEditFailed(ctx, chatID, code, err)
			return
		}
		break
	}
	setTelegramAuditStatus(ctx, telegramAuditOK)
	// Запись могла исчезнуть раньше (второй админ, другая страница) — список
	// перерисовывается в любом случае; номер страницы клампится по факту.
	a.showPlanAccessList(ctx, chatID, pageStr+":"+code)
}

// askPlanAccess — вопрос «кого добавить»: pln:avla:<код>.
func (a *App) askPlanAccess(ctx context.Context, chatID int64, code string) {
	a.askPlanTextTo(ctx, chatID, code, "plan_access", "plans.ask_access", "pln:av:"+code)
}

// hasListPlans — есть ли тарифы в режиме «по списку» (для кнопки в карточке
// пользователя).
func (a *App) hasListPlans(ctx context.Context) bool {
	plans, err := a.planList(ctx)
	if err != nil {
		return false
	}
	for i := range plans {
		if model.NormalizeAvailability(plans[i].Availability) == model.PlanAvailList {
			return true
		}
	}
	return false
}

// userEmail — почта аккаунта кабинета, подтверждённая или нет ("" — почты нет).
//
// Знак идентификатора здесь ничего не решает: после привязки Telegram аккаунт
// положительный, а почта у него осталась.
//
// Этой почтой админка ПИШЕТ записи допуска и показывает их галочками: запретить
// админу выдать допуск, пока человек не подтвердил адрес, значило бы сломать
// ровно тот случай, ради которого допуск и выдают — «выдай доступ вот этому».
func (a *App) userEmail(ctx context.Context, uid int64) string {
	if uid == 0 {
		return ""
	}
	st := a.storeRef()
	if st == nil {
		return ""
	}
	wu, err := st.GetWebUserByTgID(ctx, uid)
	if err != nil || wu == nil {
		return ""
	}
	return model.NormalizeEmail(wu.Email)
}

// userAccessEmail — та же почта, но только ПОДТВЕРЖДЁННАЯ. По ней проверяется
// допуск: список сопоставляется по адресу, и без подтверждения допуск забирал
// бы себе любой, кто зарегистрировался на чужой адрес.
func (a *App) userAccessEmail(ctx context.Context, uid int64) string {
	if uid == 0 {
		return ""
	}
	st := a.storeRef()
	if st == nil {
		return ""
	}
	wu, err := st.GetWebUserByTgID(ctx, uid)
	if err != nil || wu == nil || wu.VerifiedAt == "" {
		return ""
	}
	return model.NormalizeEmail(wu.Email)
}

// showUserPlanAccess — экран «допуски к тарифам» карточки пользователя:
// тарифы в режиме «по списку», нажатие выдаёт или отзывает допуск.
func (a *App) showUserPlanAccess(ctx context.Context, chatID, uid int64) {
	lang := a.lang(chatID)
	plans, err := a.planList(ctx)
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	st := a.storeRef()
	if st == nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	email := a.userEmail(ctx, uid)
	id := strconv.FormatInt(uid, 10)
	var rows [][]models.InlineKeyboardButton
	for i := range plans {
		p := &plans[i]
		if model.NormalizeAvailability(p.Availability) != model.PlanAvailList {
			continue
		}
		has, herr := st.HasPlanAccess(ctx, p.Code, uid, email)
		if herr != nil {
			a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
			return
		}
		mark := "➖"
		if has {
			mark = "✅"
		}
		rows = append(rows, []models.InlineKeyboardButton{
			btn(mark+" "+planTitle(lang, p), "usr:pg:"+id+":"+p.Code),
		})
	}
	if len(rows) == 0 {
		a.sendUsrKB(ctx, chatID, i18n.T(lang, "user.plans_none"),
			[][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.back"), "usr:view:"+id)}})
		return
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "usr:view:"+id)})
	a.sendUsrKB(ctx, chatID, i18n.T(lang, "user.plans_title", a.userLabelByID(ctx, uid)), rows)
}

// toggleUserPlanAccess выдаёт или отзывает допуск из карточки пользователя.
// Для e-mail-аккаунта кабинета запись пишется по почте — его синтетический
// отрицательный ID в списках не участвует.
func (a *App) toggleUserPlanAccess(ctx context.Context, chatID, uid int64, code string) {
	lang := a.lang(chatID)
	if uid == 0 || !model.ValidPlanCode(code) {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.showUserPlanAccess(ctx, chatID, uid)
		return
	}
	st := a.storeRef()
	if st == nil {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	email := a.userEmail(ctx, uid)
	if uid < 0 {
		if email == "" {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			// Синтетический аккаунт без почты — некуда писать допуск.
			a.sendUsrKB(ctx, chatID, i18n.T(lang, "user.plans_no_email"),
				[][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.back"), "usr:view:"+strconv.FormatInt(uid, 10))}})
			return
		}
	}
	has, err := st.HasPlanAccess(ctx, code, uid, email)
	if err == nil {
		err = a.AdminWebSetUserPlanAccess(ctx, uid, code, !has)
	}
	setTelegramAuditError(ctx, err)
	if errors.Is(err, errPlanGone) || errors.Is(err, errPlanNotList) {
		// Тариф исчез или ушёл из режима «по списку», пока экран висел, —
		// перерисовка всё объяснит сама.
		a.showUserPlanAccess(ctx, chatID, uid)
		return
	}
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	a.showUserPlanAccess(ctx, chatID, uid)
}

// applyPlanAccessInput принимает многострочный ввод списка допущенных:
// Telegram ID и адреса почты, разделённые пробелами, запятыми или переводами
// строк. Непонятные куски пропускаются и честно считаются.
func (a *App) applyPlanAccessInput(ctx context.Context, chatID int64, text string) {
	ui := a.getUI(chatID)
	code := ui.planCode
	ui.adminInput = ""
	ui.planCode = ""
	lang := a.lang(chatID)
	st := a.storeRef()
	if st == nil || code == "" {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}

	raw := strings.NewReplacer(",", " ", "\n", " ", ";", " ").Replace(text)
	added, skipped := 0, 0
	for _, f := range strings.Fields(raw) {
		var err error
		switch {
		case strings.Contains(f, "@"):
			email := model.NormalizeEmail(f)
			// Минимальная проверка адреса: одна @ не с краю. Сложнее не нужно —
			// список сверяется с почтой, которую ввёл сам пользователь кабинета.
			at := strings.IndexByte(email, '@')
			if at <= 0 || at == len(email)-1 || strings.Count(email, "@") != 1 {
				skipped++
				continue
			}
			err = a.grantPlanAccessChecked(ctx, code, 0, email)
		default:
			id, perr := strconv.ParseInt(f, 10, 64)
			if perr != nil || id == 0 {
				skipped++
				continue
			}
			err = a.grantPlanAccessChecked(ctx, code, id, "")
		}
		if errors.Is(err, errPlanGone) || errors.Is(err, errPlanNotList) {
			// Тариф исчез или ушёл из режима «по списку», пока админ печатал, —
			// продолжать по одной записи бессмысленно.
			if added > 0 {
				setTelegramAuditStatus(ctx, telegramAuditPartial)
			} else {
				setTelegramAuditStatus(ctx, telegramAuditFailed)
			}
			a.planEditFailed(ctx, chatID, code, errPlanGone)
			return
		}
		if err != nil {
			skipped++
			continue
		}
		added++
	}
	switch {
	case added == 0:
		setTelegramAuditStatus(ctx, telegramAuditFailed)
	case skipped > 0:
		setTelegramAuditStatus(ctx, telegramAuditPartial)
	default:
		setTelegramAuditStatus(ctx, telegramAuditOK)
	}
	a.sendPayKB(ctx, chatID, i18n.T(lang, "plans.access_added", added, skipped),
		[][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "plans.btn_access_list"), "pln:avls:0:"+code)},
			navBack(lang, "pln:av:"+code),
		})
}
