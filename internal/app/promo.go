package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func (a *App) showPromoUser(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.sendKBSection(ctx, chatID, assets.SectionPromoCode, i18n.T(lang, "promo.user_title"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "promo.btn_enter"), "pr:enter")},
		backHomeRow(lang),
	})
}

// promoRow — ввод промокода на экранах витрины: кошелька в меню может не
// быть, и тогда промокод вводится только здесь.
func promoRow(lang string) []models.InlineKeyboardButton {
	return []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.promo"), "pr:enterp")}
}

// promoUserData — кнопка ввода промокода покупателем (витрина, кошелёк,
// экран промокода).
func promoUserData(val string) bool {
	return val == "enter" || val == "enterw" || val == "enterp"
}

func (a *App) onPromoUser(ctx context.Context, chatID int64, val string) {
	back := "menu:promo"
	switch val {
	case "enter":
	case "enterw":
		// Ввод открыт из кошелька — «Отмена» возвращает туда же.
		back = "menu:balance"
	case "enterp":
		back = "menu:buy"
	default:
		return
	}
	a.getUI(chatID).awaitPromo = true
	a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "promo.ask"), back)
}

func (a *App) applyPromo(ctx context.Context, chatID int64, raw string) {
	msg, _ := a.redeemPromo(ctx, chatID, raw, model.PromoSourceBot)
	a.notify(ctx, chatID, msg)
}

// redeemPromo validates and applies a promo code, returning a localized result
// message and whether it succeeded. Shared by the chat flow and the Mini App
// so the rules (expiry, max-uses, already-used, days-need-sub) stay identical.
// source — где активируют (model.PromoSource*), уходит в историю кода.
func (a *App) redeemPromo(ctx context.Context, chatID int64, raw, source string) (string, bool) {
	lang := a.lang(chatID)
	code := strings.ToUpper(strings.TrimSpace(raw))
	if code == "" || a.store == nil {
		return i18n.T(lang, "promo.not_found"), false
	}
	p, _ := a.store.GetPromo(ctx, code)
	if p == nil {
		return i18n.T(lang, "promo.not_found"), false
	}
	if p.Disabled {
		return i18n.T(lang, "promo.disabled"), false
	}
	if p.ExpiresAt != "" {
		if t, err := time.Parse(time.RFC3339, p.ExpiresAt); err == nil && time.Now().UTC().After(t) {
			return i18n.T(lang, "promo.expired"), false
		}
	}
	if p.MaxUses > 0 && p.Used >= p.MaxUses {
		return i18n.T(lang, "promo.exhausted"), false
	}
	if done, _ := a.store.PromoRedeemedBy(ctx, code, chatID); done {
		return i18n.T(lang, "promo.already"), false
	}
	if p.Kind == model.PromoKindDays && a.onTrafficPlan(ctx, chatID) {
		return i18n.T(lang, "promo.days_traffic"), false
	}
	// Код закрепляется за пользователем ДО начисления: одновременные
	// активации не пробьют лимит. Если начислить не удалось — закрепление
	// снимается и код остаётся доступным.
	reserved, err := a.store.RedeemPromo(ctx, code, chatID, source)
	if err != nil {
		a.log.Warn("промокод: закрепление", "tg_id", chatID, "err", err)
		return i18n.T(lang, "promo.grant_fail"), false
	}
	if !reserved {
		if done, _ := a.store.PromoRedeemedBy(ctx, code, chatID); done {
			return i18n.T(lang, "promo.already"), false
		}
		// Код отключили между проверкой и закреплением.
		if cur, _ := a.store.GetPromo(ctx, code); cur != nil && cur.Disabled {
			return i18n.T(lang, "promo.disabled"), false
		}
		return i18n.T(lang, "promo.exhausted"), false
	}
	// Условия прочитаны до закрепления, а админ мог переписать код между
	// чтением и закреплением. Начисляется только то, что действует на момент
	// закрепления: условия сменились — закрепление снимается, и активация
	// проходит заново по новым (срок, лимит и вид проверяются ещё раз).
	if cur, err := a.store.GetPromo(ctx, code); err != nil || cur == nil || !samePromoTerms(p, cur) {
		a.releasePromo(code, chatID)
		if err == nil && cur != nil && promoRetries(ctx) < promoMaxRetries {
			return a.redeemPromo(withPromoRetry(ctx), chatID, raw, source)
		}
		if err == nil && cur == nil {
			return i18n.T(lang, "promo.not_found"), false
		}
		return i18n.T(lang, "promo.grant_fail"), false
	}
	switch p.Kind {
	case model.PromoKindTraffic, model.PromoKindTrafficPeriod:
		oneTime := p.Kind == model.PromoKindTraffic
		ok, reason := a.addBonusTraffic(ctx, chatID, p.Value, oneTime)
		if !ok {
			a.releasePromo(code, chatID)
			switch reason {
			case promoNoSub:
				return i18n.T(lang, "promo.need_sub"), false
			case promoNoLimit:
				return i18n.T(lang, "promo.no_limit"), false
			}
			return i18n.T(lang, "promo.grant_fail"), false
		}
		if oneTime {
			return i18n.T(lang, "promo.ok_traffic", p.Value), true
		}
		return i18n.T(lang, "promo.ok_traffic_period", p.Value), true
	case model.PromoKindDays:
		ok, found := a.addReferralDays(ctx, chatID, p.Value)
		if !ok {
			a.releasePromo(code, chatID)
			if !found {
				return i18n.T(lang, "promo.need_sub"), false
			}
			return i18n.T(lang, "promo.grant_fail"), false
		}
		return i18n.T(lang, "promo.ok_days", p.Value), true
	default:
		if err := a.store.AddBalance(ctx, chatID, int64(p.Value)*100); err != nil {
			a.releasePromo(code, chatID)
			return i18n.T(lang, "promo.grant_fail"), false
		}
		return i18n.T(lang, "promo.ok_balance", p.Value), true
	}
}

// promoKindLabel — подпись вида награды в админке.
func promoKindLabel(lang, kind string) string {
	switch kind {
	case model.PromoKindDays:
		return i18n.T(lang, "promoadm.kind_days")
	case model.PromoKindTraffic:
		return i18n.T(lang, "promoadm.kind_traffic")
	case model.PromoKindTrafficPeriod:
		return i18n.T(lang, "promoadm.kind_traffic_period")
	}
	return i18n.T(lang, "promoadm.kind_balance")
}

// promoLimitLabel — лимит активаций для админки. Отрицательный лимит бот
// раньше принимал из опечатки; в базе такой код не активирует никто, и
// показывается он честно — нулём, а не бесконечностью.
func promoLimitLabel(p *model.PromoCode) string {
	switch {
	case p.MaxUses > 0:
		return strconv.Itoa(p.MaxUses)
	case p.MaxUses < 0:
		return "0"
	}
	return "∞"
}

// promoRefHash — пометка ссылки на код хэшем в данных кнопок.
const promoRefHash = "~"

// promoRef — как код попадает в данные кнопок (pr:v:…, pr:off:…). У Telegram
// на данные кнопки 64 байта, и один слишком длинный код (созданный до
// предела длины или перенесённый импортом) сделал бы весь список кодов
// неотправляемым. Такие коды идут коротким хэшем.
func promoRef(code string) string {
	if len(code) <= maxPromoCodeBytes {
		return code
	}
	sum := sha256.Sum256([]byte(code))
	return promoRefHash + hex.EncodeToString(sum[:8])
}

// promoByRef находит код по данным кнопки: сам код или хэш длинного кода.
func (a *App) promoByRef(ctx context.Context, ref string) (*model.PromoCode, error) {
	if a.store == nil || ref == "" {
		return nil, nil
	}
	p, err := a.store.GetPromo(ctx, ref)
	if p != nil || err != nil || !strings.HasPrefix(ref, promoRefHash) {
		return p, err
	}
	list, err := a.store.ListPromos(ctx)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if len(list[i].Code) > maxPromoCodeBytes && promoRef(list[i].Code) == ref {
			return &list[i], nil
		}
	}
	return nil, nil
}

// showPromoAdmin — список кодов; кнопка кода открывает его карточку.
func (a *App) showPromoAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	var promos []model.PromoCode
	if a.store != nil {
		promos, _ = a.store.ListPromos(ctx)
	}
	var lines []string
	rows := [][]models.InlineKeyboardButton{}
	for i := range promos {
		p := &promos[i]
		exp := i18n.T(lang, "promoadm.no_expiry")
		if p.ExpiresAt != "" {
			exp = formatExpire(p.ExpiresAt, lang)
		}
		line := fmt.Sprintf("<code>%s</code> — %s %d · %d/%s · %s", html.EscapeString(p.Code), promoKindLabel(lang, p.Kind), p.Value, p.Used, promoLimitLabel(p), exp)
		label := p.Code + " · " + strconv.Itoa(p.Used) + "/" + promoLimitLabel(p)
		if p.Disabled {
			line = i18n.T(lang, "promoadm.mark_off") + " " + line
			label = i18n.T(lang, "promoadm.mark_off") + " " + label
		} else {
			label = "🏷 " + label
		}
		lines = append(lines, line)
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "pr:v:"+promoRef(p.Code)+":0")})
	}
	body := i18n.T(lang, "promoadm.empty")
	if len(lines) > 0 {
		body = strings.Join(lines, "\n") + "\n\n" + i18n.T(lang, "promoadm.list_hint")
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "promoadm.btn_add"), "pr:add")})
	rows = append(rows, navBack(lang, "menu:marketing"))
	a.sendKBSection(ctx, chatID, assets.SectionPromoCode, i18n.T(lang, "promoadm.title", body), rows)
}

// promoUsesPageSize — сколько активаций показываем на одной странице карточки.
const promoUsesPageSize = 20

// promoSourceLabel — место активации для админки; пусто — неизвестно.
func promoSourceLabel(lang, src string) string {
	switch src {
	case model.PromoSourceBot:
		return i18n.T(lang, "promoadm.src_bot")
	case model.PromoSourceMiniApp:
		return i18n.T(lang, "promoadm.src_miniapp")
	case model.PromoSourceWeb:
		return i18n.T(lang, "promoadm.src_web")
	}
	return ""
}

// promoUseTime — время активации в МСК, как и сроки в остальной админке.
func promoUseTime(raw string) string {
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t.In(displayTZ).Format("02.01.2006 15:04")
	}
	return raw
}

// showPromoCard — карточка кода: условия, кто и когда активировал, кнопки
// отключения и удаления.
// ref — код или его хэш из данных кнопки (promoRef).
func (a *App) showPromoCard(ctx context.Context, chatID int64, ref string, page int) {
	lang := a.lang(chatID)
	if a.store == nil {
		return
	}
	p, err := a.promoByRef(ctx, ref)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	if p == nil {
		a.showPromoAdmin(ctx, chatID)
		return
	}
	if page < 0 {
		page = 0
	}
	list, total, err := a.store.PromoRedemptions(ctx, p.Code, promoUsesPageSize, page*promoUsesPageSize)
	if err != nil {
		a.sendHome(ctx, chatID, "❌ "+err.Error())
		return
	}
	pages := (total + promoUsesPageSize - 1) / promoUsesPageSize
	if page >= pages && pages > 0 {
		page = pages - 1
		list, _, err = a.store.PromoRedemptions(ctx, p.Code, promoUsesPageSize, page*promoUsesPageSize)
		if err != nil {
			a.sendHome(ctx, chatID, "❌ "+err.Error())
			return
		}
	}
	exp := i18n.T(lang, "promoadm.no_expiry")
	if p.ExpiresAt != "" {
		exp = formatExpire(p.ExpiresAt, lang)
	}
	state := i18n.T(lang, "promoadm.state_on")
	if p.Disabled {
		state = i18n.T(lang, "promoadm.state_off")
	}
	text := i18n.T(lang, "promoadm.card", html.EscapeString(p.Code), p.Value, promoKindLabel(lang, p.Kind),
		strconv.Itoa(p.Used)+" / "+promoLimitLabel(p), exp, state)
	if total == 0 {
		text += "\n\n" + i18n.T(lang, "promoadm.uses_empty")
	} else {
		var b strings.Builder
		b.WriteString(i18n.T(lang, "promoadm.uses_title", total))
		for i, r := range list {
			line := strconv.Itoa(page*promoUsesPageSize+i+1) + ". " + a.userLabelByID(ctx, r.TelegramID) +
				" — " + promoUseTime(r.CreatedAt)
			if src := promoSourceLabel(lang, r.Source); src != "" {
				line += " · " + src
			}
			b.WriteString("\n" + line)
		}
		text += "\n\n" + b.String()
	}
	rows := [][]models.InlineKeyboardButton{}
	if nav := paginationRow("pr:v:"+promoRef(p.Code)+":", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
		rows = append(rows, nav)
	}
	if p.Disabled {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "promoadm.btn_on"), "pr:on:"+promoRef(p.Code))})
	} else {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "promoadm.btn_off"), "pr:off:"+promoRef(p.Code))})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "promoadm.btn_del"), "pr:del:"+promoRef(p.Code))},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "menu:promoadmin"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	)
	a.sendKBSection(ctx, chatID, assets.SectionPromoCode, text, rows)
}

func (a *App) onPromoAdmin(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	action, arg, _ := strings.Cut(val, ":")
	switch action {
	case "add":
		a.getUI(chatID).adminInput = "promo_create"
		a.askInput(ctx, chatID, i18n.T(lang, "promoadm.ask_create"), "menu:promoadmin")
	case "v":
		// pr:v:КОД:СТРАНИЦА. В самом коде может быть «:» — номер страницы
		// берём с конца.
		code, page := arg, 0
		if i := strings.LastIndexByte(arg, ':'); i >= 0 {
			if n, err := strconv.Atoi(arg[i+1:]); err == nil {
				code, page = arg[:i], n
			}
		}
		a.showPromoCard(ctx, chatID, code, page)
	case "off", "on", "del":
		// arg — код или хэш длинного кода; старые кнопки «🗑 КОД» из истории
		// чата несут сам код.
		p, err := a.promoByRef(ctx, arg)
		if err == nil && p != nil {
			if action == "del" {
				err = a.AdminWebDeletePromo(ctx, p.Code)
			} else {
				err = a.AdminWebSetPromoDisabled(ctx, p.Code, action == "off")
			}
		}
		setTelegramAuditError(ctx, err)
		if err != nil {
			a.sendHome(ctx, chatID, "❌ "+err.Error())
			return
		}
		if action == "del" || p == nil {
			a.showPromoAdmin(ctx, chatID)
			return
		}
		a.showPromoCard(ctx, chatID, arg, 0)
	}
}

func (a *App) createPromoFromText(ctx context.Context, chatID int64, text string) {
	lang := a.lang(chatID)
	err := a.AdminWebCreatePromo(ctx, text)
	setTelegramAuditError(ctx, err)
	switch {
	case errors.Is(err, errPromoCodeTooLong):
		a.sendHome(ctx, chatID, i18n.T(lang, "promoadm.code_too_long", maxPromoCodeBytes))
		return
	case errors.Is(err, errInvalidPromo):
		a.sendHome(ctx, chatID, i18n.T(lang, "promoadm.bad_format"))
		return
	case err != nil:
		a.sendHome(ctx, chatID, i18n.T(lang, "err.storage"))
		return
	}
	a.showPromoAdmin(ctx, chatID)
}

// errPromoCodeTooLong — код длиннее maxPromoCodeBytes.
var errPromoCodeTooLong = errors.New("promo code too long")

// promoFromText разбирает «КОД ВИД ЗНАЧЕНИЕ [ЛИМИТ] [ДНЕЙ]» — общий разбор
// бота и веба.
func promoFromText(text string) (model.PromoCode, error) {
	f := strings.Fields(text)
	if len(f) < 3 || len(f) > 5 {
		return model.PromoCode{}, errInvalidPromo
	}
	kind := strings.ToLower(f[1])
	if kind != model.PromoKindBalance && kind != model.PromoKindDays &&
		kind != model.PromoKindTraffic && kind != model.PromoKindTrafficPeriod {
		return model.PromoCode{}, errInvalidPromo
	}
	// Длина — у кода в том виде, в каком он ляжет в базу: у части букв
	// заглавная длиннее строчной в байтах. Предел держит коды короткими
	// для данных кнопок (64 байта у Telegram) и ссылок t.me.
	code := strings.ToUpper(f[0])
	if len(code) > maxPromoCodeBytes {
		return model.PromoCode{}, errPromoCodeTooLong
	}
	value, err := strconv.Atoi(f[2])
	if err != nil || value <= 0 {
		return model.PromoCode{}, errInvalidPromo
	}
	// Гигабайты уезжают в панель байтами: без верхней границы опечатка в
	// значении переполняет int64 и превращает подарок в отрицательный потолок.
	if isTrafficKind(kind) && value > maxPromoTrafficGB {
		return model.PromoCode{}, errInvalidPromo
	}
	// ЛИМИТ и ДНЕЙ — только неотрицательные числа. Раньше опечатка молча
	// превращалась в «без лимита»/«бессрочно», а отрицательный лимит — в
	// код, который в списке «∞», но не активирует никто.
	maxUses := 0
	if len(f) >= 4 {
		maxUses, err = strconv.Atoi(f[3])
		if err != nil || maxUses < 0 {
			return model.PromoCode{}, errInvalidPromo
		}
	}
	expires := ""
	if len(f) >= 5 {
		d, err := strconv.Atoi(f[4])
		if err != nil || d < 0 || d > maxPromoDays {
			return model.PromoCode{}, errInvalidPromo
		}
		if d > 0 {
			expires = time.Now().UTC().Add(time.Duration(d) * 24 * time.Hour).Format(time.RFC3339)
		}
	}
	return model.PromoCode{Code: code, Kind: kind, Value: value, MaxUses: maxUses, ExpiresAt: expires}, nil
}

// releasePromo снимает закрепление кода за человеком, когда начислить бонус
// не удалось.
//
// Контекст ФОНОВЫЙ, а не вызывающего: отказ чаще всего и означает, что у
// запроса кончился дедлайн (мини-апп даёт 12 секунд, внутри — два похода в
// панель). На мёртвом контексте компенсация падала молча, и код списывался
// навсегда: человек получал «вы уже активировали этот промокод» без бонуса.
// samePromoTerms — те же ли условия у кода: вид, размер, лимит и срок.
// Счётчик активаций не в счёт — он меняется сам.
func samePromoTerms(a, b *model.PromoCode) bool {
	return a.Kind == b.Kind && a.Value == b.Value && a.MaxUses == b.MaxUses && a.ExpiresAt == b.ExpiresAt
}

// promoMaxRetries — сколько раз активация начинается заново, если условия
// кода меняются прямо во время неё.
const promoMaxRetries = 2

type promoRetryKey struct{}

func promoRetries(ctx context.Context) int {
	n, _ := ctx.Value(promoRetryKey{}).(int)
	return n
}

func withPromoRetry(ctx context.Context) context.Context {
	return context.WithValue(ctx, promoRetryKey{}, promoRetries(ctx)+1)
}

func (a *App) releasePromo(code string, chatID int64) {
	if a.store == nil {
		return
	}
	if err := a.store.ReleasePromo(a.bgContext(), code, chatID); err != nil {
		a.log.Warn("промокод: откат закрепления", "tg_id", chatID, "code", code, "err", err)
	}
}

// Причины отказа промокода на трафик — отдельно от «не получилось»: человеку
// нужно понимать, что делать дальше.
const (
	promoNoSub   = "no_sub"
	promoNoLimit = "no_limit"
)

// maxPromoCodeBytes — потолок длины кода в байтах (кириллица — два байта на
// букву).
const maxPromoCodeBytes = 40

// maxPromoDays — потолок срока действия кода (100 лет): больше
// time.Duration в днях переполняется и срок уезжает в прошлое.
const maxPromoDays = 36500

// maxPromoTrafficGB — потолок значения кода на трафик (1 ПБ). Больше не бывает
// подарков, а меньше — не переполняет int64 при переводе в байты.
const maxPromoTrafficGB = 1024 * 1024

const bytesPerGB = int64(1024 * 1024 * 1024)

// addBonusTraffic поднимает потолок трафика в панели на gb гигабайт.
//
// Срок, сквады и лимит устройств не трогаются — ровно как у бонусных дней:
// подарок обязан быть подарком, а не переприменкой чужих условий. Бонус живёт
// до следующей оплаты: покупка перезаписывает потолок трафиком тарифа.
func (a *App) addBonusTraffic(ctx context.Context, tgID int64, gb int, oneTime bool) (bool, string) {
	if gb <= 0 || gb > maxPromoTrafficGB {
		return false, ""
	}
	panel := a.panelClient()
	if panel == nil {
		return false, ""
	}
	// Замок тот же, что сериализует выдачу подписки по человеку: потолок
	// читается и переписывается двумя запросами, и без него две активации
	// подряд (или активация в момент покупки) теряли бы одну из прибавок.
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(tgID, 10))]
	lk.Lock()
	defer lk.Unlock()

	pu, err := panel.FindByTelegramID(ctx, tgID)
	if err != nil {
		a.log.Warn("бонусный трафик: поиск в панели", "tg_id", tgID, "err", err)
		return false, ""
	}
	// Учётки нет — это единственный случай, когда отвечаем «сначала оформите
	// подписку». Недоступная панель на этот ответ права не даёт.
	if pu == nil {
		return false, promoNoSub
	}
	// Истёкшая подписка: гигабайты уехали бы в мёртвую учётку и сгорели бы при
	// первой же покупке, а код при этом списался бы. Отказываем, как и при
	// отсутствии учётки, — человеку сначала нужна живая подписка.
	if exp, perr := time.Parse(time.RFC3339, pu.ExpireAt); perr == nil && !exp.After(time.Now().UTC()) {
		return false, promoNoSub
	}
	// Нулевой потолок в панели означает безлимит. Прибавка к нему не просто
	// бесполезна — она бы этот безлимит ОТОБРАЛА, выставив конечное число.
	if pu.TrafficLimit <= 0 {
		return false, promoNoLimit
	}
	add := int64(gb) * bytesPerGB
	// База — потолок без прежнего подарка, если тот уже отработал: иначе
	// отработавшая прибавка молча становилась бы постоянной, а следующая
	// запись про неё уже не помнила.
	base, carry := a.trafficBonusBase(ctx, tgID, pu)
	want := base + add
	if want < base {
		return false, ""
	}
	// Запись о разовом подарке готовится ДО похода в панель: она же нужна и в
	// ветке потерянного ответа, где патч мог примениться.
	bonus := nextTrafficBonus(pu, add, carry, want, oneTime)
	if strings.EqualFold(pu.Strategy, "NO_RESET") {
		bonus = nil
	}
	if err := panel.SetTrafficLimit(ctx, pu.Ref, want); err != nil {
		// Ошибка не означает, что панель НЕ применила патч: оборванный ответ,
		// таймаут запроса и 502 от прокси выглядят одинаково. Отдать код
		// обратно вслепую значит выдать бонус дважды, поэтому перечитываем
		// потолок — уже на фоновом контексте, дедлайн вызывающего к этому
		// моменту чаще всего и кончился.
		if a.bonusTrafficApplied(tgID, want) {
			a.log.Warn("бонусный трафик: ответ панели потерян, потолок применён", "tg_id", tgID, "err", err)
			a.saveTrafficBonus(tgID, bonus)
			a.invalidateSubCache(tgID)
			return true, ""
		}
		a.log.Warn("бонусный трафик: начисление", "tg_id", tgID, "err", err)
		return false, ""
	}
	a.saveTrafficBonus(tgID, bonus)
	a.invalidateSubCache(tgID)
	return true, ""
}

// bonusTrafficApplied перечитывает потолок в панели после неудачного ответа:
// true — прибавка на месте, начисление считать состоявшимся.
func (a *App) bonusTrafficApplied(tgID int64, want int64) bool {
	limit, ok := a.trafficLimitNow(tgID)
	return ok && limit >= want
}

// trafficLimitNow — потолок трафика в панели; ok=false — панель не ответила.
func (a *App) trafficLimitNow(tgID int64) (limit int64, ok bool) {
	panel := a.panelClient()
	if panel == nil {
		return 0, false
	}
	pu, err := panel.FindByTelegramID(a.bgContext(), tgID)
	if err != nil || pu == nil {
		return 0, false
	}
	return pu.TrafficLimit, true
}

func isTrafficKind(kind string) bool {
	return kind == model.PromoKindTraffic || kind == model.PromoKindTrafficPeriod
}

// trafficBonusBase — от какого потолка считать новую прибавку и сколько
// подарочных байтов переносится в новую запись.
//
// Прежний подарок бывает трёх видов. Учётку переписали (покупка, рука админа)
// — подарка в потолке нет, база это текущий потолок, переносить нечего.
// Подарок жив, период тот же — прибавки складываются. Период сменился, а
// потолок наш — подарок отработал: вычитаем его прямо сейчас, иначе он так и
// останется в потолке навсегда.
func (a *App) trafficBonusBase(ctx context.Context, tgID int64, pu *remnawave.PanelUser) (int64, int64) {
	prev := a.storedTrafficBonus(ctx, tgID)
	if prev == nil || !prev.SameAccount(pu.TrafficLimit, pu.ExpireAt) {
		return pu.TrafficLimit, 0
	}
	if prev.Spent(pu.TrafficResetAt) {
		base := pu.TrafficLimit - prev.Bytes
		if base <= 0 {
			return pu.TrafficLimit, 0
		}
		return base, 0
	}
	return pu.TrafficLimit, prev.Bytes
}

func (a *App) storedTrafficBonus(ctx context.Context, tgID int64) *model.TrafficBonus {
	if a.store == nil {
		return nil
	}
	u, err := a.store.GetUser(ctx, tgID)
	if err != nil || u == nil {
		return nil
	}
	return u.TrafficBonus
}

// nextTrafficBonus — что записать о подарке после этой выдачи.
//
// Постоянная прибавка своей записи не заводит, но потолок она меняет — и
// прежняя запись о разовом подарке обязана узнать про новый потолок, иначе
// проход решит, что подарка в панели больше нет, и тихо его забудет.
func nextTrafficBonus(pu *remnawave.PanelUser, add, carry, want int64, oneTime bool) *model.TrafficBonus {
	bytes := carry
	if oneTime {
		bytes += add
	}
	if bytes <= 0 {
		return nil
	}
	return &model.TrafficBonus{
		Bytes:   bytes,
		Limit:   want,
		Expire:  pu.ExpireAt,
		ResetAt: pu.TrafficResetAt,
	}
}

// saveTrafficBonus пишет запись о подарке. Контекст фоновый: выдача уже
// состоялась в панели, и дедлайн запроса тут ни при чём. Незаписанный подарок
// останется у человека навсегда — это подарок сверх обещанного, а не потеря,
// поэтому падать некуда, но в журнал сказать надо.
func (a *App) saveTrafficBonus(tgID int64, bonus *model.TrafficBonus) {
	if a.store == nil {
		return
	}
	if err := a.store.SetTrafficBonus(a.bgContext(), tgID, bonus); err != nil {
		a.log.Error("подарочный трафик не записан — останется постоянным", "tg_id", tgID, "err", err)
	}
}
