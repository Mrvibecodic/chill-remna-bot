package app

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func (a *App) trialCfg() (enabled bool, days, gb, hwid int, intSq []string, extSq string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return
	}
	t := a.botCfg.Trial
	return t.Enabled, t.Days, t.TrafficGB, t.DeviceLimit, append([]string(nil), t.InternalSquads...), t.ExternalSquadUUID
}

func (a *App) showTrialAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	enabled, days, gb, hwid, intSq, extSq := a.trialCfg()
	statusKey := "admin.off"
	if enabled {
		statusKey = "admin.on"
	}
	gbStr := i18n.T(lang, "trial.unlimited")
	if gb > 0 {
		gbStr = strconv.Itoa(gb) + " GB"
	}
	hwidStr := i18n.T(lang, "pricing.hwid_default")
	if hwid > 0 {
		hwidStr = strconv.Itoa(hwid)
	}
	internalCSV, externalName := a.squadNames(ctx, intSq, extSq)
	a.mu.Lock()
	strat := ""
	allowBuy := false
	var reset model.TrialConfig
	if a.botCfg != nil {
		strat = a.botCfg.Trial.Strategy
		allowBuy = a.botCfg.Trial.AllowBuy
		reset = a.botCfg.Trial
	}
	a.mu.Unlock()
	stratStr := i18n.T(lang, "trial.strat_inherit")
	if model.ValidStrategy(strat) {
		stratStr = strat
	}
	buyKey := "admin.off"
	if allowBuy {
		buyKey = "admin.on"
	}
	resetStr := i18n.T(lang, "trial.reset_off")
	if reset.ResetUnused && reset.ResetUnusedMax > 0 {
		resetStr = i18n.T(lang, "trial.reset_on", reset.ResetUnusedMax, reset.ResetUnusedPct)
	}
	emailStr := i18n.T(lang, "trial.email_off")
	if reset.Email {
		emailStr = i18n.T(lang, "trial.email_on")
	}
	addSubStr := i18n.T(lang, "trial.addsub_off")
	if reset.AddSub {
		addSubStr = i18n.T(lang, "trial.addsub_on")
	}
	body := i18n.T(lang, "trial.title",
		i18n.T(lang, statusKey), days, gbStr, hwidStr, stratStr, i18n.T(lang, buyKey), resetStr, emailStr, addSubStr, internalCSV, externalName)

	// Переключатель называет, что включает: на экране правил свои тумблеры.
	onKey := "trial.btn_off"
	if enabled {
		onKey = "trial.btn_on"
	}
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, onKey), "trial:toggle")},
		{btn(i18n.T(lang, "trial.btn_quick"), "trial:quick")},
		{btn(i18n.T(lang, "trial.btn_days"), "trial:days"), btn(i18n.T(lang, "trial.btn_gb"), "trial:gb")},
		{btn(i18n.T(lang, "trial.btn_hwid"), "trial:hwid"), btn(i18n.T(lang, "trial.btn_squads"), "trial:squads")},
		{btn(i18n.T(lang, "trial.btn_strategy"), "trial:strategy"), btn(i18n.T(lang, "trial.btn_rules"), "trial:rules")},
		{btn(i18n.T(lang, "btn.back"), "menu:payplans"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	}
	a.sendPayKB(ctx, chatID, body, rows)
}

// showTrialRules — «Триал → Правила»: покупка во время триала, триал
// аккаунтам по почте, доп-подписка и возврат неиспользованного.
func (a *App) showTrialRules(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.mu.Lock()
	var tr model.TrialConfig
	if a.botCfg != nil {
		tr = a.botCfg.Trial
	}
	a.mu.Unlock()
	buyStr, buyBtn := i18n.T(lang, "trial.buy_off"), "trial.btn_buy_off"
	if tr.AllowBuy {
		buyStr, buyBtn = i18n.T(lang, "trial.buy_on"), "trial.btn_buy_on"
	}
	emailStr, emailBtn := i18n.T(lang, "trial.email_off"), "trial.btn_email_off"
	if tr.Email {
		emailStr, emailBtn = i18n.T(lang, "trial.email_short_on"), "trial.btn_email_on"
	}
	addSubStr, addSubBtn := i18n.T(lang, "trial.addsub_off"), "trial.btn_addsub_off"
	if tr.AddSub {
		addSubStr, addSubBtn = i18n.T(lang, "trial.addsub_on"), "trial.btn_addsub_on"
	}
	resetStr, resetBtn := i18n.T(lang, "trial.reset_off"), "trial.btn_reset_off"
	if tr.ResetUnused {
		resetBtn = "trial.btn_reset_on"
		if tr.ResetUnusedMax > 0 {
			resetStr = i18n.T(lang, "trial.reset_on", tr.ResetUnusedMax, tr.ResetUnusedPct)
		}
	}
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, buyBtn), "trial:allowbuy")},
		{btn(i18n.T(lang, emailBtn), "trial:email")},
		{btn(i18n.T(lang, addSubBtn), "trial:addsub")},
		{btn(i18n.T(lang, resetBtn), "trial:resettoggle")},
	}
	// Сколько раз и порог нужны только включённому возврату.
	if tr.ResetUnused {
		rows = append(rows, []models.InlineKeyboardButton{
			btn(i18n.T(lang, "trial.btn_reset"), "trial:resetmax"),
			btn(i18n.T(lang, "trial.btn_reset_pct"), "trial:resetpct"),
		})
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "menu:trial"), btn(i18n.T(lang, "btn.home"), "menu:home")})
	a.sendPayKB(ctx, chatID, i18n.T(lang, "trial.rules_title", buyStr, emailStr, addSubStr, resetStr), rows)
}

func (a *App) onTrialAdmin(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	action, arg, _ := strings.Cut(val, ":")
	switch action {
	case "rules":
		a.showTrialRules(ctx, chatID)
	case "toggle":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.Trial.Enabled = !a.botCfg.Trial.Enabled
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showTrialAdmin(ctx, chatID)
	case "allowbuy":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.Trial.AllowBuy = !a.botCfg.Trial.AllowBuy
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showTrialRules(ctx, chatID)
	case "email":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.Trial.Email = !a.botCfg.Trial.Email
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showTrialRules(ctx, chatID)
	case "addsub":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.Trial.AddSub = !a.botCfg.Trial.AddSub
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showTrialRules(ctx, chatID)
	case "resettoggle":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.Trial.ResetUnused = !a.botCfg.Trial.ResetUnused
			// Включили впервые — потолок повторов обязан быть ненулевым,
			// иначе тумблер «включено» ничего не делает и выглядит поломкой.
			if a.botCfg.Trial.ResetUnused && a.botCfg.Trial.ResetUnusedMax <= 0 {
				a.botCfg.Trial.ResetUnusedMax = 1
			}
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showTrialRules(ctx, chatID)
	case "resetpct":
		a.getUI(chatID).adminInput = "trial_reset_pct"
		a.askInput(ctx, chatID, i18n.T(lang, "trial.ask_reset_pct"), "trial:rules")
	case "resetmax":
		a.getUI(chatID).adminInput = "trial_reset_max"
		a.askInput(ctx, chatID, i18n.T(lang, "trial.ask_reset_max"), "trial:rules")
	case "days":
		a.getUI(chatID).adminInput = "trial_days"
		a.askInput(ctx, chatID, i18n.T(lang, "trial.ask_days"), "menu:trial")
	case "gb":
		a.getUI(chatID).adminInput = "trial_gb"
		a.askInput(ctx, chatID, i18n.T(lang, "trial.ask_gb"), "menu:trial")
	case "hwid":
		a.sendKB(ctx, chatID, i18n.T(lang, "trial.ask_hwid"), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "pricing.dev_1"), "trial:hwidset:1"),
				btn(i18n.T(lang, "pricing.dev_3"), "trial:hwidset:3")},
			{btn(i18n.T(lang, "pricing.dev_custom"), "trial:hwidset:custom")},
			{btn(i18n.T(lang, "pricing.dev_default"), "trial:hwidset:0")},
			{btn(i18n.T(lang, "btn.back"), "menu:trial"), btn(i18n.T(lang, "btn.home"), "menu:home")},
		})
	case "hwidset":
		if arg == "custom" {
			a.getUI(chatID).adminInput = "trial_hwid"
			a.askInput(ctx, chatID, i18n.T(lang, "trial.ask_hwid_custom"), "menu:trial")
			return
		}
		n, _ := strconv.Atoi(arg)
		a.setTrialHWID(n)
		_ = a.saveBotConfig(ctx)
		a.showTrialAdmin(ctx, chatID)
	case "squads":
		a.showTrialSquads(ctx, chatID)
	case "intsq":
		live := a.liveSquads(ctx)
		a.toggleTrialInternal(arg)
		a.pruneTrialSquads(live)
		_ = a.saveBotConfig(ctx)
		a.showTrialSquads(ctx, chatID)
	case "extsq":
		live := a.liveSquads(ctx)
		a.toggleTrialExternal(arg)
		a.pruneTrialSquads(live)
		_ = a.saveBotConfig(ctx)
		a.showTrialSquads(ctx, chatID)
	case "quick":
		a.startTrialQuick(ctx, chatID)
	case "strategy":
		a.sendKB(ctx, chatID, i18n.T(lang, "trial.ask_strategy"), [][]models.InlineKeyboardButton{
			{btn("📅 MONTH", "trial:setstrat:MONTH"), btn("🗓 WEEK", "trial:setstrat:WEEK")},
			{btn("🔁 MONTH_ROLLING", "trial:setstrat:MONTH_ROLLING")},
			{btn("📆 DAY", "trial:setstrat:DAY"), btn("♾ NO_RESET", "trial:setstrat:NO_RESET")},
			{btn(i18n.T(lang, "trial.strat_btn_inherit"), "trial:setstrat:-")},
			{btn(i18n.T(lang, "btn.back"), "menu:trial"), btn(i18n.T(lang, "btn.home"), "menu:home")},
		})
	case "setstrat":
		v := arg
		if v == "-" || !model.ValidStrategy(v) {
			// «Как у тарифа» и любой подделанный callback — сброс к наследованию.
			v = ""
		}
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.Trial.Strategy = v
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showTrialAdmin(ctx, chatID)
	}
}

func (a *App) showTrialSquads(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	panel := a.panelClient()
	back := []models.InlineKeyboardButton{
		btn(i18n.T(lang, "btn.back"), "menu:trial"),
		btn(i18n.T(lang, "btn.home"), "menu:home"),
	}
	if panel == nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "squads.no_panel"), [][]models.InlineKeyboardButton{back})
		return
	}
	intSquads, _ := panel.ListSquads(ctx)
	extSquads, _ := panel.ListExternalSquads(ctx)
	live := panel.LiveSquads(ctx)
	_, _, _, _, activeInt, activeExt := a.trialCfg()
	rows, gone := squadPickRows(lang, live, intSquads, extSquads, squadPick{
		selInt:   activeInt,
		selExt:   activeExt,
		intCB:    func(u string) string { return "trial:intsq:" + u },
		extCB:    func(u string) string { return "trial:extsq:" + u },
		extHead:  "trial:noop",
		extRadio: true,
	})
	rows = append(rows, back)
	a.sendPayKB(ctx, chatID, i18n.T(lang, "trial.squads_title", len(intSquads), len(extSquads), len(activeInt))+goneSquadsHint(lang, gone), rows)
}

// pruneTrialSquads убирает из настроек триала сквады, удалённые в панели.
func (a *App) pruneTrialSquads(live remnawave.LiveSquads) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return
	}
	t := &a.botCfg.Trial
	t.InternalSquads, t.ExternalSquadUUID = pruneGoneSquads(live, t.InternalSquads, t.ExternalSquadUUID)
}

type trialQuickDraft struct {
	days      int
	trafficGB int
}

func (a *App) startTrialQuick(ctx context.Context, chatID int64) {
	ui := a.getUI(chatID)
	ui.trialQuick = trialQuickDraft{}
	ui.adminInput = "trial_q_days"
	a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "trial.q_days"), "menu:trial")
}

func (a *App) toggleTrialInternal(uuid string) {
	if uuid == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return
	}
	a.botCfg.Trial.InternalSquads = toggleString(a.botCfg.Trial.InternalSquads, uuid)
}

func (a *App) toggleTrialExternal(uuid string) {
	if uuid == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return
	}
	if a.botCfg.Trial.ExternalSquadUUID == uuid {
		a.botCfg.Trial.ExternalSquadUUID = ""
	} else {
		a.botCfg.Trial.ExternalSquadUUID = uuid
	}
}

func (a *App) setTrialDays(n int) {
	if n < 0 {
		n = 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg != nil {
		a.botCfg.Trial.Days = n
	}
}

func (a *App) setTrialGB(n int) {
	if n < 0 {
		n = 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg != nil {
		a.botCfg.Trial.TrafficGB = n
	}
}

func (a *App) setTrialHWID(n int) {
	if n < 0 {
		n = 0
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg != nil {
		a.botCfg.Trial.DeviceLimit = n
	}
}

// setTrialResetPct — порог «не воспользовался» в процентах лимита.
// 100 и больше означало бы «возвращать всем подряд», поэтому потолок 99.
func (a *App) setTrialResetPct(n int) {
	if n < 0 {
		n = 0
	}
	if n > 99 {
		n = 99
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg != nil {
		a.botCfg.Trial.ResetUnusedPct = n
	}
}

// setTrialResetMax — сколько раз одному человеку можно вернуть триал.
// Ноль выключает возврат целиком: иначе тот, кто никогда не купит, крутил бы
// пробный период бесконечно.
func (a *App) setTrialResetMax(n int) {
	if n < 0 {
		n = 0
	}
	if n > 10 {
		n = 10
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return
	}
	a.botCfg.Trial.ResetUnusedMax = n
	if n == 0 {
		a.botCfg.Trial.ResetUnused = false
	}
}

func (a *App) trialAvailable(ctx context.Context, chatID int64) bool {
	a.mu.Lock()
	enabled := a.botCfg != nil && a.botCfg.Trial.Enabled && a.botCfg.Trial.Days > 0
	a.mu.Unlock()
	if !enabled || a.store == nil {
		return false
	}
	u, _ := a.store.GetUser(ctx, chatID)
	if u == nil {
		return true
	}
	return u.TrialUsedAt == "" && u.SubExpireAt == ""
}

func (a *App) activateTrial(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	if a.syncPanelAccount(ctx, chatID) {
		if u, _ := a.store.GetUser(ctx, chatID); u != nil && u.SubExpireAt != "" {
			a.notify(ctx, chatID, i18n.T(lang, "sync.linked", formatExpire(u.SubExpireAt, lang)))
		}
	}
	link, expireAt, ok, err := a.trialOnce(ctx, chatID)
	if !ok {
		if expireAt != "" {
			a.sendHome(ctx, chatID, i18n.T(lang, "sync.linked", formatExpire(expireAt, lang)))
			return
		}
		a.sendHome(ctx, chatID, i18n.T(lang, "trial.not_available"))
		return
	}
	if err != nil {
		a.sendHome(ctx, chatID, i18n.T(lang, "trial.fail", a.clientErr(ctx, chatID, "триал", err)))
		return
	}
	a.sendSubActive(ctx, chatID, link, expireAt)
}

// trialOnce — проверка доступности и выдача под пер-пользовательским замком.
//
// Порознь они не работают: чат и веб-поверхности живут в разных горутинах, и
// два одновременных запроса успевали пройти проверку оба — триал выдавался
// дважды, а дни складывались. Замок тот же, что сериализует выдачу подписки по
// пользователю. ok=false — триал недоступен (выдачи не было); expireAt тогда
// непуст, если вместо триала нашлась и привязалась живая учётка в панели.
func (a *App) trialOnce(ctx context.Context, chatID int64) (link, expireAt string, ok bool, err error) {
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(chatID, 10))]
	lk.Lock()
	defer lk.Unlock()
	// Гость мини-аппа мог ещё не писать боту: без строки отметка о триале не запишется.
	if a.store != nil {
		if err := a.store.UpsertUser(ctx, chatID); err != nil {
			return "", "", true, err
		}
	}
	if !a.trialAvailable(ctx, chatID) {
		return "", "", false, nil
	}
	held, taken, err := a.panelAccountTaken(ctx, chatID)
	if err != nil {
		return "", "", true, err
	}
	if taken {
		return "", held, false, nil
	}
	link, expireAt, err = a.trialProvision(ctx, chatID)
	return link, expireAt, true, err
}

// panelAccountTaken — учётка в панели, которая привязывается вместо триала:
// чужая с живой подпиской или своя, кроме истёкшей после возврата триала.
// held — срок, если подписка жива. Ошибка панели — триал не выдаётся.
// Вызывать под finalizeUserLk.
func (a *App) panelAccountTaken(ctx context.Context, chatID int64) (held string, taken bool, err error) {
	panel := a.panelClient()
	if panel == nil {
		return "", false, nil
	}
	pu, err := panel.FindByTelegramID(ctx, chatID)
	if err != nil || pu == nil {
		return "", false, err
	}
	alive := panelSubAlive(pu.ExpireAt)
	if !alive && (!remnawave.IsBotUsername(pu.Username, chatID) || a.trialWasReturned(ctx, chatID)) {
		return "", false, nil
	}
	a.markPanelLinked(ctx, chatID, pu.ExpireAt)
	a.log.Info("триал: в панели уже есть учётка, триал не выдан", "tg_id", chatID, "panel_user", pu.Username)
	if alive {
		held = pu.ExpireAt
	}
	return held, true, nil
}

// trialProvision performs the panel-side trial provisioning and bookkeeping
// (no chat messages, no availability check). Shared source of truth for the
// chat handler and the Mini App. Callers must check trialAvailable first.
func (a *App) trialProvision(ctx context.Context, chatID int64) (string, string, error) {
	a.mu.Lock()
	panel := a.panel
	tr := a.botCfg.Trial
	// Набор сквадов уезжает в панель уже без замка, а админка правит его на
	// месте — append идёт по тому же массиву, поэтому здесь нужна своя копия.
	tr.InternalSquads = append([]string(nil), tr.InternalSquads...)
	// Своя стратегия триала главнее сетки; пусто (или потерянное откатом
	// поле) — стратегия сетки, как всегда было.
	strategy := a.botCfg.Pricing.ResetStrategy()
	if model.ValidStrategy(tr.Strategy) {
		strategy = tr.Strategy
	}
	a.mu.Unlock()
	if panel == nil {
		return "", "", errors.New("panel offline")
	}
	link, expireAt, err := panel.CreateOrUpdateUserDays(ctx, chatID, tr.Days, remnawave.UserLimits{
		TrafficBytes: int64(tr.TrafficGB) * 1024 * 1024 * 1024,
		// «0 = безлимит» в настройках триала — тоже осознанный ноль.
		TrafficSet:     true,
		DeviceLimit:    tr.DeviceLimit,
		InternalSquads: tr.InternalSquads,
		ExternalSquad:  tr.ExternalSquadUUID,
		Strategy:       strategy,
	})
	if err != nil {
		return "", "", err
	}
	link = a.rewriteSub(link)
	if a.store != nil {
		// Триал уже выдан в панели. Если отметка об использовании не запишется,
		// проверка доступности снова скажет «можно» — и триал будет выдаваться
		// сколько угодно раз. Молчать тут нельзя: зовём админа.
		markErr := a.store.SetTrialUsed(ctx, chatID, time.Now().UTC().Format(time.RFC3339))
		_ = a.store.AddPayment(ctx, &model.Payment{
			TelegramID: chatID, Method: model.PayMethodTrial, Months: 0, Amount: "—",
			Status: model.PaymentPaid,
		})
		if err := a.store.SetSubExpiry(ctx, chatID, expireAt, "trial"); err != nil && markErr == nil {
			markErr = err
		}
		if markErr != nil {
			a.log.Error("триал выдан, но не записан", "tg_id", chatID, "err", markErr)
			// Фоновый контекст: запрос из мини-аппа мог уже отмениться, а это
			// единственный сигнал о том, что триал стал бесконечным.
			bg := a.bgContext()
			alang := a.lang(a.cfg.AdminID)
			a.notify(bg, a.cfg.AdminID, i18n.T(alang, "admin.trial_unrecorded", a.userLabelByID(bg, chatID)))
		}
	}
	a.invalidateSubCache(chatID)
	// Триал не сбрасывает трафик основной подписки — значит и доп-подписке нельзя.
	a.syncAddSubTrial(ctx, chatID)
	return link, expireAt, nil
}
