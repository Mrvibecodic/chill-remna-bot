package app

import (
	"context"
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func (a *App) botUsername(ctx context.Context) string {
	a.botUserMu.Lock()
	u := a.botUser
	a.botUserMu.Unlock()
	if u != "" {
		return u
	}
	if a.b == nil {
		return ""
	}
	me, err := a.b.GetMe(ctx)
	if err != nil || me == nil || me.Username == "" {
		return ""
	}
	a.botUserMu.Lock()
	a.botUser = me.Username
	a.botUserMu.Unlock()
	return me.Username
}

func (a *App) referralLink(ctx context.Context, chatID int64) string {
	u := a.botUsername(ctx)
	if u == "" {
		return ""
	}
	return fmt.Sprintf("https://t.me/%s?start=ref_%d", u, chatID)
}

// cabinetReferralLink — личная ссылка на сайт кабинета: по ней приходят те,
// у кого нет Telegram. Пусто, когда кабинет выключен или у бота нет адреса.
func (a *App) cabinetReferralLink(chatID int64) string {
	if !a.CabinetEnabled() {
		return ""
	}
	u := a.cabinetURL()
	if u == "" {
		return ""
	}
	return u + "?ref=" + strconv.FormatInt(chatID, 10)
}

func (a *App) referralCfg() model.ReferralConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.ReferralConfig{}
	}
	a.botCfg.NormalizeReferral()
	return a.botCfg.Referral
}

// bindReferrer привязывает новичка к пригласившему по ссылке ref_<id>.
// onPay — разовые бонусы ждут первой оплаты новичка даже в режиме «за
// регистрацию» (аккаунт по почте, вход в кабинет до ручной проверки).
func (a *App) bindReferrer(ctx context.Context, chatID int64, payload string, onPay bool) {
	if a.store == nil || !a.referralCfg().Enabled {
		return
	}
	if u, _ := a.store.GetUser(ctx, chatID); u != nil {
		return
	}
	ref, rr := a.payloadReferrer(ctx, chatID, payload)
	if rr == nil {
		return
	}
	a.attachReferrer(ctx, chatID, ref, onPay)
}

// payloadReferrer — пригласивший из параметра ref_<id>: его id и строка.
// nil — параметр не реферальный, ссылка на самого себя или пригласившего
// бот не знает.
func (a *App) payloadReferrer(ctx context.Context, chatID int64, payload string) (int64, *model.User) {
	if a.store == nil {
		return 0, nil
	}
	rest, ok := strings.CutPrefix(payload, "ref_")
	if !ok {
		return 0, nil
	}
	ref, err := strconv.ParseInt(strings.TrimSpace(rest), 10, 64)
	if err != nil || ref == 0 || ref == chatID {
		return 0, nil
	}
	rr, _ := a.store.GetUser(ctx, ref)
	if rr == nil && ref < 0 {
		// Ссылка разослана аккаунтом кабинета до привязки Telegram: номер с
		// тех пор сменился, человек находится по прежнему.
		if id, _ := a.store.WebUserByPrevID(ctx, ref); id != 0 && id != chatID {
			ref = id
			rr, _ = a.store.GetUser(ctx, ref)
		}
	}
	if rr == nil {
		return 0, nil
	}
	return ref, rr
}

// attachReferrer записывает новичку пригласившего и платит бонусы по
// правилам рефералки. Проверки «новичок ли это» — на вызывающем.
func (a *App) attachReferrer(ctx context.Context, chatID, ref int64, onPay bool) {
	_ = a.store.UpsertUser(ctx, chatID)
	if err := a.store.SetReferredBy(ctx, chatID, ref); err != nil {
		return
	}
	// Отметка ставится в любом режиме: переключат на «за регистрацию» —
	// отложенный бонус всё равно дождётся оплаты, а не пропадёт.
	if onPay {
		if err := a.store.SetRefOnPay(ctx, chatID); err != nil {
			a.log.Warn("реферальный бонус не отложен до оплаты", "err", err, "invitee", chatID)
		}
		return
	}
	if a.referralCfg().OnFirstPay {
		return
	}
	a.payReferralBonus(ctx, chatID, false)
}

func (a *App) grantReferralBonus(ctx context.Context, telegramID int64) {
	cfg := a.referralCfg()
	if !cfg.Enabled || a.store == nil {
		return
	}
	// В режиме «бонус за регистрацию» платим здесь только отложенным при
	// привязке (см. bindReferrer).
	if !cfg.OnFirstPay {
		if u, _ := a.store.GetUser(ctx, telegramID); u == nil || !u.RefOnPay {
			return
		}
	}
	a.payReferralBonus(ctx, telegramID, true)
}

// payReferralBonus платит разовые бонусы приглашения. atPay — заход из оплаты:
// при неудаче следующая покупка повторит; заход при привязке единственный.
func (a *App) payReferralBonus(ctx context.Context, telegramID int64, atPay bool) {
	if a.store == nil {
		return
	}
	u, _ := a.store.GetUser(ctx, telegramID)
	if u == nil || u.ReferredBy == 0 || u.RefBonusPaid {
		return
	}
	cfg := a.referralCfg()
	if !cfg.Enabled {
		return
	}
	ref := u.ReferredBy
	// Отметка «выплачено» ставится ТОЛЬКО после удачного начисления.
	//
	// Раньше она стояла безусловно, а начисление честно отказывает, когда у
	// пригласившего нет учётки в панели или панель недоступна. У только что
	// зарегистрировавшегося учётки заведомо нет — значит бонус днями сгорал
	// почти всегда, и второй попытки не было никогда: повторный проход
	// выходит по этой самой отметке. С промокодами такое уже сделано
	// правильно — там закрепление откатывается (см. promo.go).
	//
	// Решает бонус ПРИГЛАСИВШЕГО: он главный, и повтор не должен задваивать
	// его. Неудачу по бонусу приглашённого пишем в журнал.
	//
	// Флаг «выплачено» в базе один на обе выплаты, поэтому и повтор возможен
	// только целиком: если бонус пригласившего не прошёл, приглашённому не
	// платим тоже — иначе следующая покупка начислила бы ему второй раз (и
	// третий, и четвёртый: отметка так и не ставится).
	//
	// Но повтор бывает не всегда. При привязке (bindReferrer, режим «бонус
	// по ссылке») сюда заходят ровно один раз, и второго захода не будет
	// никогда. Откладывать там значит потерять приветственный бонус насовсем,
	// поэтому там платим и метим несмотря на неудачу у пригласившего.
	retryLater := atPay
	granted := true
	if cfg.BonusValue > 0 {
		switch cfg.BonusKind {
		case model.ReferralBonusDays:
			ok, found := a.addReferralDays(ctx, ref, cfg.BonusValue)
			switch {
			case ok:
				a.notify(ctx, ref, i18n.T(a.lang(ref), "ref.bonus_days", cfg.BonusValue))
			case !found:
				// Учётки пригласившего на панели нет — начислять дни некуда, и
				// само это не изменится (человек раздаёт ссылки, а подписку не
				// покупал). Повторять поход в панель на каждой покупке
				// бессмысленно, а держать из-за него приветственный бонус
				// приглашённого — вредно: он не придёт никогда.
				granted = false
				retryLater = false
				a.log.Warn("реферальный бонус днями некуда начислить: пригласившего нет на панели", "ref", ref, "invitee", telegramID)
			default:
				granted = false
				a.log.Warn("реферальный бонус днями не начислен, повторим позже", "ref", ref, "invitee", telegramID)
			}
		default:
			if err := a.store.AddBalance(ctx, ref, int64(cfg.BonusValue)*100); err == nil {
				_ = a.store.AddRefEarned(ctx, ref, int64(cfg.BonusValue)*100)
				a.notify(ctx, ref, i18n.T(a.lang(ref), "ref.bonus_balance", cfg.BonusValue))
			} else {
				granted = false
				a.log.Warn("реферальный бонус на баланс не начислен, повторим позже", "err", err, "ref", ref)
			}
		}
	}
	// One-time welcome bonus to the invited friend (paid together, once).
	if (granted || !retryLater) && cfg.InviteeValue > 0 {
		switch cfg.InviteeKind {
		case model.ReferralBonusDays:
			if ok, _ := a.addReferralDays(ctx, telegramID, cfg.InviteeValue); ok {
				a.notify(ctx, telegramID, i18n.T(a.lang(telegramID), "ref.invitee_days", cfg.InviteeValue))
			} else {
				a.log.Warn("приветственный бонус днями не начислен", "invitee", telegramID)
			}
		case model.ReferralBonusBalance:
			if err := a.store.AddBalance(ctx, telegramID, int64(cfg.InviteeValue)*100); err == nil {
				a.notify(ctx, telegramID, i18n.T(a.lang(telegramID), "ref.invitee_balance", cfg.InviteeValue))
			} else {
				a.log.Warn("приветственный бонус на баланс не начислен", "err", err, "invitee", telegramID)
			}
		}
	}
	if !granted && retryLater {
		return
	}
	if !granted {
		a.log.Warn("бонус пригласившему потерян: повторить негде", "ref", ref, "invitee", telegramID)
	}
	_ = a.store.SetRefBonusPaid(ctx, telegramID)
}

// creditReferralPercent credits the referrer a share of the buyer's payment on
// every purchase (recurring), independent of the one-time bonus.
func (a *App) creditReferralPercent(ctx context.Context, telegramID int64, amount string) {
	if a.store == nil {
		return
	}
	cfg := a.referralCfg()
	if !cfg.Enabled || cfg.Percent <= 0 {
		return
	}
	u, _ := a.store.GetUser(ctx, telegramID)
	if u == nil || u.ReferredBy == 0 {
		return
	}
	// Баланс рефералки ведётся в рублях: валютные платежи (EUR/USD у Tribute,
	// «⭐» у Stars) в рублёвый процент не конвертируем — иначе 10.00 EUR
	// зачислялись бы как процент от 10 рублей.
	rub, isRub := parseAmountRubOnly(amount)
	if !isRub {
		a.log.Info("referral percent skipped: non-RUB payment", "tg_id", telegramID, "amount", amount)
		return
	}
	kopecks := int64(rub*100 + 0.5)
	earn := kopecks * int64(cfg.Percent) / 100
	if earn <= 0 {
		return
	}
	ref := u.ReferredBy
	if err := a.store.AddBalance(ctx, ref, earn); err != nil {
		return
	}
	_ = a.store.AddRefEarned(ctx, ref, earn)
	a.notify(ctx, ref, i18n.T(a.lang(ref), "ref.percent_earned", kopecksToRub(earn)))
}

func (a *App) addReferralDays(ctx context.Context, ref int64, days int) (ok, found bool) {
	panel := a.panelClient()
	// Бонусные дни только сдвигают срок окончания. Лимиты и сквады остаются
	// теми, что человек оплатил: applyLimits перезаписывает в панели лишь
	// непустые поля, поэтому набор здесь намеренно пустой. Раньше сюда
	// подставлялись глобальные Plan/Pricing, и любые бонусные дни
	// (реферальные ИЛИ промокод kind=days) сбрасывали купленный набор сквадов
	// на общий — в том числе внутри самой покупки, сразу после применения
	// условий оплаченного срока.
	limits := remnawave.UserLimits{}
	// found=false означает «у человека точно нет учётки на панели»: только с
	// ним промокод на дни отвечает «сначала оформите подписку». Недоступная
	// панель — это не отсутствие подписки, поэтому found=true.
	if panel == nil {
		return false, true
	}
	pu, err := panel.FindByTelegramID(ctx, ref)
	if err != nil {
		a.log.Warn("бонусные дни: поиск в панели", "tg_id", ref, "err", err)
		return false, true
	}
	if pu == nil {
		return false, false
	}
	if a.onTrafficPlan(ctx, ref) {
		a.log.Info("бонусные дни: трафик-тариф, не начисляются", "tg_id", ref)
		return false, false
	}
	// В грейсе бонусные дни считаются от сегодня и завершают грейс.
	glk := a.graceLock(ref)
	glk.Lock()
	grace := a.graceForGrant(ctx, ref)
	limits.FromToday = grace != nil
	_, expireAt, err := panel.CreateOrUpdateUserDays(ctx, ref, days, limits)
	if err == nil && grace != nil {
		a.graceAfterGrant(ctx, panel, grace, limits, false)
	}
	glk.Unlock()
	if err != nil {
		a.log.Warn("бонусные дни: начисление", "tg_id", ref, "err", err)
		return false, true
	}
	a.invalidateSubCache(ref)
	// Bonus days only extend the expiry — A's traffic is not reset, so B's isn't either.
	a.syncAddSub(ctx, ref, false)
	if a.store != nil {
		// Вид подписки не меняем: бонусные дни продлевают триал как триал.
		kind := "paid"
		if u, _ := a.store.GetUser(ctx, ref); u != nil && u.NotifyKind != "" {
			kind = u.NotifyKind
		}
		_ = a.store.SetSubExpiry(ctx, ref, expireAt, kind)
	}
	return true, true
}

func (a *App) showReferral(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	if !a.referralCfg().Enabled {
		a.sendKBSection(ctx, chatID, assets.SectionReferral, i18n.T(lang, "ref.disabled"), [][]models.InlineKeyboardButton{backHomeRow(lang)})
		return
	}
	cfg := a.referralCfg()
	link := a.referralLink(ctx, chatID)
	count := 0
	if a.store != nil {
		count, _ = a.store.CountReferrals(ctx, chatID)
	}
	bonus := i18n.T(lang, "ref.bonus_balance_n", cfg.BonusValue)
	if cfg.BonusKind == model.ReferralBonusDays {
		bonus = i18n.T(lang, "ref.bonus_days_n", cfg.BonusValue)
	}
	when := i18n.T(lang, "ref.when_pay")
	if !cfg.OnFirstPay {
		when = i18n.T(lang, "ref.when_reg")
	}
	earned := int64(0)
	if a.store != nil {
		if u, _ := a.store.GetUser(ctx, chatID); u != nil {
			earned = u.RefEarned
		}
	}
	extra := ""
	if cfg.InviteeValue > 0 && cfg.InviteeKind != "" {
		inv := i18n.T(lang, "ref.bonus_balance_n", cfg.InviteeValue)
		if cfg.InviteeKind == model.ReferralBonusDays {
			inv = i18n.T(lang, "ref.bonus_days_n", cfg.InviteeValue)
		}
		extra += "\n" + i18n.T(lang, "ref.also_friend", inv)
	}
	if cfg.Percent > 0 {
		extra += "\n" + i18n.T(lang, "ref.also_percent", cfg.Percent)
	}
	if note := a.referralTrafficNote(ctx, chatID, lang); note != "" {
		extra += "\n" + note
	}
	text := i18n.T(lang, "ref.user", bonus, when, extra, count, kopecksToRub(earned), link)
	if cl := a.cabinetReferralLink(chatID); cl != "" {
		text += i18n.T(lang, "ref.cabinet_link", html.EscapeString(cl))
	}
	a.sendKBSection(ctx, chatID, assets.SectionReferral, text, [][]models.InlineKeyboardButton{backHomeRow(lang)})
}

func (a *App) showReferralAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	cfg := a.referralCfg()
	mark := func(b bool) string {
		if b {
			return "✅"
		}
		return "❌"
	}
	kind := i18n.T(lang, "refadm.kind_balance")
	if cfg.BonusKind == model.ReferralBonusDays {
		kind = i18n.T(lang, "refadm.kind_days")
	}
	when := i18n.T(lang, "refadm.when_pay")
	if !cfg.OnFirstPay {
		when = i18n.T(lang, "refadm.when_reg")
	}
	inviteeDesc := i18n.T(lang, "refadm.invitee_off")
	if cfg.InviteeKind != "" {
		ik := i18n.T(lang, "refadm.kind_balance")
		if cfg.InviteeKind == model.ReferralBonusDays {
			ik = i18n.T(lang, "refadm.kind_days")
		}
		inviteeDesc = strconv.Itoa(cfg.InviteeValue) + " (" + ik + ")"
	}
	text := i18n.T(lang, "refadm.title", mark(cfg.Enabled), kind, cfg.BonusValue, when, inviteeDesc, cfg.Percent)
	a.sendKBSection(ctx, chatID, assets.SectionReferral, text, [][]models.InlineKeyboardButton{
		{toggleBtn(lang, cfg.Enabled, "ref:toggle")},
		{btn(i18n.T(lang, "refadm.btn_kind"), "ref:kind"), btn(i18n.T(lang, "refadm.btn_value"), "ref:value")},
		{btn(i18n.T(lang, "refadm.btn_when"), "ref:when")},
		{btn(i18n.T(lang, "refadm.btn_invitee_kind"), "ref:ikind"), btn(i18n.T(lang, "refadm.btn_invitee_value"), "ref:ivalue")},
		{btn(i18n.T(lang, "refadm.btn_percent"), "ref:percent")},
		navBack(lang, "menu:marketing"),
	})
}

func (a *App) onReferralAdmin(ctx context.Context, chatID int64, val string) {
	switch val {
	case "toggle":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.NormalizeReferral()
			a.botCfg.Referral.Enabled = !a.botCfg.Referral.Enabled
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showReferralAdmin(ctx, chatID)
	case "kind":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.NormalizeReferral()
			if a.botCfg.Referral.BonusKind == model.ReferralBonusDays {
				a.botCfg.Referral.BonusKind = model.ReferralBonusBalance
			} else {
				a.botCfg.Referral.BonusKind = model.ReferralBonusDays
			}
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showReferralAdmin(ctx, chatID)
	case "when":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.NormalizeReferral()
			a.botCfg.Referral.OnFirstPay = !a.botCfg.Referral.OnFirstPay
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showReferralAdmin(ctx, chatID)
	case "value":
		a.getUI(chatID).adminInput = "ref_value"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "refadm.ask_value"), "menu:refadmin")
	case "ikind":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.NormalizeReferral()
			switch a.botCfg.Referral.InviteeKind {
			case "":
				a.botCfg.Referral.InviteeKind = model.ReferralBonusBalance
			case model.ReferralBonusBalance:
				a.botCfg.Referral.InviteeKind = model.ReferralBonusDays
			default:
				a.botCfg.Referral.InviteeKind = ""
			}
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showReferralAdmin(ctx, chatID)
	case "ivalue":
		a.getUI(chatID).adminInput = "ref_invitee_value"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "refadm.ask_invitee_value"), "menu:refadmin")
	case "percent":
		a.getUI(chatID).adminInput = "ref_percent"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "refadm.ask_percent"), "menu:refadmin")
	}
}

func (a *App) referralTrafficNote(ctx context.Context, uid int64, lang string) string {
	plans, err := a.planList(ctx)
	if err != nil {
		return ""
	}
	var lines []string
	traffic := false
	for i := range plans {
		p := &plans[i]
		if !p.IsTraffic() || !p.Enabled {
			continue
		}
		switch model.NormalizeAvailability(p.Availability) {
		case model.PlanAvailLink:
			if a.userPlanCode(ctx, uid) != p.Code {
				continue
			}
		case model.PlanAvailList:
			if !a.planAccessibleFor(ctx, p, uid) {
				continue
			}
		}
		traffic = true
		t := trafficTerms(p)
		if t.RefGB > 0 {
			lines = append(lines, i18n.T(lang, refToKeys[t.RefTo].screen, planTitleHTML(lang, p), t.RefGB))
		}
	}
	switch {
	case len(lines) > 0:
		lines = append(lines, i18n.T(lang, "ref.traffic_only_gb"))
	case traffic:
		lines = append(lines, i18n.T(lang, "ref.no_traffic"))
	}
	lines = slices.DeleteFunc(lines, func(s string) bool { return s == "" })
	return strings.Join(lines, "\n")
}
