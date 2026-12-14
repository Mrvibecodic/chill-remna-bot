package app

import (
	"context"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// Раздел «Продажи → Тарифы → ⏳ Грейс»: настройки грейса после окончания
// оплаченного срока (см. grace.go).

func (a *App) showGraceAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	g := a.graceCfg()
	status := i18n.T(lang, "admin.off")
	onKey := "grace.btn_off"
	if g.Enabled {
		status, onKey = i18n.T(lang, "admin.on"), "grace.btn_on"
	}
	traffic := i18n.T(lang, "trial.unlimited")
	if g.TrafficGB > 0 {
		traffic = strconv.Itoa(g.TrafficGB) + " GB"
	}
	hwid := i18n.T(lang, "grace.keep")
	if g.DeviceLimit > 0 {
		hwid = strconv.Itoa(g.DeviceLimit)
	}
	var ints []string
	if g.InternalSquad != "" {
		ints = []string{g.InternalSquad}
	}
	intName, extName := a.squadNames(ctx, ints, g.ExternalSquad)
	if g.InternalSquad == "" {
		intName = i18n.T(lang, "grace.keep")
	}
	if g.ExternalSquad == "" {
		extName = i18n.T(lang, "grace.keep")
	}
	exit := i18n.T(lang, "admin.off")
	exitKey := "grace.btn_exit_off"
	if g.ResetTrafficExit {
		exit, exitKey = i18n.T(lang, "admin.on"), "grace.btn_exit_on"
	}
	active := 0
	if st := a.storeRef(); st != nil {
		active, _ = st.CountActiveGraces(ctx)
	}
	body := i18n.T(lang, "grace.title", status, g.Days, traffic, resetName(lang, g.Strategy), hwid, intName, extName, exit, active)
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, onKey), "grace:toggle")},
		{btn(i18n.T(lang, "grace.btn_days"), "grace:days"), btn(i18n.T(lang, "grace.btn_gb"), "grace:gb")},
		{btn(i18n.T(lang, "grace.btn_hwid"), "grace:hwid"), btn(i18n.T(lang, "grace.btn_strategy"), "grace:strategy")},
		{btn(i18n.T(lang, "grace.btn_squads"), "grace:squads")},
		{btn(i18n.T(lang, exitKey), "grace:exit")},
		{btn(i18n.T(lang, "btn.back"), "menu:payplans"), btn(i18n.T(lang, "btn.home"), "menu:home")},
	}
	a.sendPayKB(ctx, chatID, body, rows)
}

// editGrace меняет настройки грейса в памяти и сохраняет конфиг.
func (a *App) editGrace(ctx context.Context, change func(*model.GraceConfig)) {
	a.mu.Lock()
	if a.botCfg != nil {
		change(&a.botCfg.Grace)
	}
	a.mu.Unlock()
	_ = a.saveBotConfig(ctx)
}

func (a *App) onGraceAdmin(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	action, arg, _ := strings.Cut(val, ":")
	back := [][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.back"), "menu:grace"), btn(i18n.T(lang, "btn.home"), "menu:home")}}
	switch action {
	case "toggle":
		a.editGrace(ctx, func(g *model.GraceConfig) { g.Enabled = !g.Enabled })
		a.showGraceAdmin(ctx, chatID)
	case "exit":
		a.editGrace(ctx, func(g *model.GraceConfig) { g.ResetTrafficExit = !g.ResetTrafficExit })
		a.showGraceAdmin(ctx, chatID)
	case "days":
		a.getUI(chatID).adminInput = "grace_days"
		a.askInput(ctx, chatID, i18n.T(lang, "grace.ask_days", model.GraceMaxDays), "menu:grace")
	case "gb":
		a.getUI(chatID).adminInput = "grace_gb"
		a.askInput(ctx, chatID, i18n.T(lang, "grace.ask_gb"), "menu:grace")
	case "hwid":
		a.sendKB(ctx, chatID, i18n.T(lang, "grace.ask_hwid"), append([][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "pricing.dev_1"), "grace:hwidset:1"), btn(i18n.T(lang, "pricing.dev_3"), "grace:hwidset:3")},
			{btn(i18n.T(lang, "pricing.dev_custom"), "grace:hwidset:custom")},
			{btn(i18n.T(lang, "grace.btn_keep"), "grace:hwidset:0")},
		}, back...))
	case "hwidset":
		if arg == "custom" {
			a.getUI(chatID).adminInput = "grace_hwid"
			a.askInput(ctx, chatID, i18n.T(lang, "grace.ask_hwid_custom"), "menu:grace")
			return
		}
		n, _ := strconv.Atoi(arg)
		a.editGrace(ctx, func(g *model.GraceConfig) { g.DeviceLimit = max(n, 0) })
		a.showGraceAdmin(ctx, chatID)
	case "strategy":
		a.sendKB(ctx, chatID, i18n.T(lang, "grace.ask_strategy"), append([][]models.InlineKeyboardButton{
			{btn("📅 MONTH", "grace:setstrat:MONTH"), btn("🗓 WEEK", "grace:setstrat:WEEK")},
			{btn("🔁 MONTH_ROLLING", "grace:setstrat:MONTH_ROLLING")},
			{btn("📆 DAY", "grace:setstrat:DAY"), btn("♾ NO_RESET", "grace:setstrat:NO_RESET")},
		}, back...))
	case "setstrat":
		if model.ValidStrategy(arg) {
			a.editGrace(ctx, func(g *model.GraceConfig) { g.Strategy = arg })
		}
		a.showGraceAdmin(ctx, chatID)
	case "squads":
		a.showGraceSquads(ctx, chatID)
	case "intsq", "extsq":
		// Сквад на грейс один: нажатие на выбранный снимает выбор.
		a.editGrace(ctx, func(g *model.GraceConfig) {
			cur := &g.InternalSquad
			if action == "extsq" {
				cur = &g.ExternalSquad
			}
			if *cur == arg {
				*cur = ""
			} else {
				*cur = arg
			}
		})
		a.showGraceSquads(ctx, chatID)
	}
}

func (a *App) showGraceSquads(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	panel := a.panelClient()
	back := []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), "menu:grace"), btn(i18n.T(lang, "btn.home"), "menu:home")}
	if panel == nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "squads.no_panel"), [][]models.InlineKeyboardButton{back})
		return
	}
	intSquads, _ := panel.ListSquads(ctx)
	extSquads, _ := panel.ListExternalSquads(ctx)
	live := panel.LiveSquads(ctx)
	g := a.graceCfg()
	var sel []string
	if g.InternalSquad != "" {
		sel = []string{g.InternalSquad}
	}
	rows, gone := squadPickRows(lang, live, intSquads, extSquads, squadPick{
		selInt:   sel,
		selExt:   g.ExternalSquad,
		intCB:    func(u string) string { return "grace:intsq:" + u },
		extCB:    func(u string) string { return "grace:extsq:" + u },
		extHead:  "grace:noop",
		extRadio: true,
	})
	rows = append(rows, back)
	a.sendPayKB(ctx, chatID, i18n.T(lang, "grace.squads_title")+goneSquadsHint(lang, gone), rows)
}

// graceInput — ответы на вопросы раздела «Грейс». false — ввод не отсюда.
func (a *App) graceInput(ctx context.Context, chatID int64, ui *uiState, text string) bool {
	field := ui.adminInput
	switch field {
	case "grace_days", "grace_gb", "grace_hwid":
	default:
		return false
	}
	lang := a.lang(chatID)
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 0 || (field == "grace_days" && (n < 1 || n > model.GraceMaxDays)) {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.askInput(ctx, chatID, i18n.T(lang, "admin.invalid_integer"), "menu:grace")
		return true
	}
	ui.adminInput = ""
	a.editGrace(ctx, func(g *model.GraceConfig) {
		switch field {
		case "grace_days":
			g.Days = n
		case "grace_gb":
			g.TrafficGB = n
		case "grace_hwid":
			g.DeviceLimit = n
		}
	})
	a.showGraceAdmin(ctx, chatID)
	return true
}
