package app

import (
	"context"
	"database/sql"
	"errors"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

func (a *App) showAddSubAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.mu.Lock()
	c := a.botCfg.AddSub
	// Набор сквадов читается ниже без замка, а правится он на месте — копия.
	c.InternalSquads = append([]string(nil), c.InternalSquads...)
	a.mu.Unlock()

	squadNames, _ := a.squadNames(ctx, c.InternalSquads, "")
	if squadNames == "" {
		squadNames = i18n.T(lang, "admin.none")
	}
	state := i18n.T(lang, "addsub.off")
	if c.Enabled {
		state = i18n.T(lang, "addsub.on")
	}
	traffic := i18n.T(lang, "addsub.unlimited")
	if c.TrafficGB > 0 {
		traffic = strconv.Itoa(c.TrafficGB) + " GB"
	}
	toggleLabel := i18n.T(lang, "addsub.btn_enable")
	if c.Enabled {
		toggleLabel = i18n.T(lang, "addsub.btn_disable")
	}
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name = i18n.T(lang, "addsub.default_name")
	}
	desc := strings.TrimSpace(c.Description)
	if desc == "" {
		desc = i18n.T(lang, "admin.none")
	}
	title := i18n.T(lang, "addsub.title", state, traffic, squadNames) +
		"\n\n" + i18n.T(lang, "addsub.texts_line", html.EscapeString(name), html.EscapeString(desc))
	rows := [][]models.InlineKeyboardButton{
		{btn(toggleLabel, "addsub:toggle")},
		{btn(i18n.T(lang, "addsub.btn_gb"), "addsub:gb"), btn(i18n.T(lang, "addsub.btn_squads"), "addsub:squads")},
		{btn(i18n.T(lang, "addsub.btn_name"), "addsub:name"), btn(i18n.T(lang, "addsub.btn_desc"), "addsub:desc")},
	}
	if c.Enabled {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "addsub.btn_sync"), "addsub:sync")})
	}
	rows = append(rows, []models.InlineKeyboardButton{
		btn(i18n.T(lang, "btn.back"), "menu:payplans"), btn(i18n.T(lang, "btn.home"), "menu:home"),
	})
	a.sendPayKB(ctx, chatID, title, rows)
}

func (a *App) onAddSubAdmin(ctx context.Context, chatID int64, val string) {
	action, arg, _ := strings.Cut(val, ":")
	switch action {
	case "toggle":
		a.mu.Lock()
		if a.botCfg != nil {
			a.botCfg.AddSub.Enabled = !a.botCfg.AddSub.Enabled
			a.botCfg.AddSub.Init = true
		}
		a.mu.Unlock()
		_ = a.saveBotConfig(ctx)
		a.showAddSubAdmin(ctx, chatID)
	case "gb":
		a.getUI(chatID).adminInput = "addsub_gb"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "addsub.ask_gb"), "menu:addsub")
	case "name":
		a.getUI(chatID).adminInput = "addsub_name"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "addsub.ask_name"), "menu:addsub")
	case "desc":
		a.getUI(chatID).adminInput = "addsub_desc"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "addsub.ask_desc"), "menu:addsub")
	case "squads", "refresh", "noop":
		a.showAddSubSquads(ctx, chatID)
	case "int":
		a.toggleAddSubInternal(ctx, chatID, arg)
		a.showAddSubSquads(ctx, chatID)
	case "sync":
		switch arg {
		case "upd", "all", "go":
			// go — кнопка экрана прежних версий: она создавала доп-подписки.
			if a.startAddSubBackfill(ctx, chatID, arg == "upd", "telegram") {
				setTelegramAuditStatus(ctx, telegramAuditAccepted)
			} else {
				setTelegramAuditStatus(ctx, telegramAuditFailed)
			}
		default:
			a.sendPayKB(ctx, chatID, i18n.T(a.lang(chatID), "addsub.sync_confirm"), [][]models.InlineKeyboardButton{
				{btn(i18n.T(a.lang(chatID), "addsub.btn_sync_upd"), "addsub:sync:upd")},
				{btn(i18n.T(a.lang(chatID), "addsub.btn_sync_all"), "addsub:sync:all")},
				{btn(i18n.T(a.lang(chatID), "btn.back"), "menu:addsub")},
			})
		}
	}
}

// addSubBackfillBudget bounds the whole backfill run, so an unreachable panel
// can't leave the goroutine (and the "syncing" flag) alive forever.
const addSubBackfillBudget = 2 * time.Hour

// addSubBackfillPage is the panel page size for the backfill walk, and
// addSubBackfillPause paces the per-user upserts so the walk never floods the
// panel with requests.
const (
	addSubBackfillPage  = 100
	addSubBackfillPause = 50 * time.Millisecond
)

// startAddSubBackfill mirrors the add-on subscription onto every active
// bot-owned panel user. Without it, enabling the feature only reaches users at
// their next purchase — everyone already paid up would stay without B (and so
// without the merge) until they renew. onlyExisting — режим «обновить тем, у
// кого есть»: условия пишутся в созданные доп-подписки, новые не создаются.
func (a *App) startAddSubBackfill(ctx context.Context, chatID int64, onlyExisting bool, source string) bool {
	lang := a.lang(chatID)
	panel, enabled, opt := a.addSubOptions(false)
	opt.OnlyExisting = onlyExisting
	// The explicit admin action is the only place allowed to move a legacy-named
	// add-on onto the discoverable name (it deletes the old panel user).
	opt.MigrateLegacyName = true
	if !enabled || panel == nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "addsub.sync_off"), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "btn.back"), "menu:addsub")},
		})
		return false
	}
	if !a.addSubSyncing.CompareAndSwap(false, true) {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "addsub.sync_busy"), [][]models.InlineKeyboardButton{
			{btn(i18n.T(lang, "btn.back"), "menu:addsub")},
		})
		return false
	}
	a.sendPayKB(ctx, chatID, i18n.T(lang, "addsub.sync_started"), [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, "btn.back"), "menu:addsub")},
	})
	mode := "addsub.btn_sync_all"
	if onlyExisting {
		mode = "addsub.btn_sync_upd"
	}
	head := "<b>" + i18n.T(lang, mode) + "</b>\n"
	a.spawn(func() {
		defer a.addSubSyncing.Store(false)
		bg, cancel := context.WithTimeout(a.bgContext(), addSubBackfillBudget)
		st := a.addSubBackfill(bg, panel, opt)
		cancel()
		// The report goes out on its own context: when the run stops because the
		// budget expired, bg is already dead and the admin would hear nothing.
		rep, repCancel := context.WithTimeout(a.bgContext(), 30*time.Second)
		defer repCancel()
		a.recordBackgroundAdminAudit(rep, chatID, source, "addsub:sync_result", st.auditStatus())
		if st.err != nil {
			a.notify(rep, chatID, head+i18n.T(lang, "addsub.sync_err", html.EscapeString(st.err.Error()), st.ok, st.migrated, st.failed))
			return
		}
		a.notify(rep, chatID, head+i18n.T(lang, "addsub.sync_done", st.ok, st.migrated, st.failed))
	})
	return true
}

// addSubStats is what a backfill run has done so far.
type addSubStats struct {
	ok       int // add-on created or updated
	migrated int // add-on moved off the legacy name
	failed   int
	err      error
}

func (st addSubStats) auditStatus() int {
	if st.err == nil && st.failed == 0 {
		return telegramAuditOK
	}
	if st.ok > 0 || st.migrated > 0 {
		return telegramAuditPartial
	}
	return telegramAuditFailed
}

// addSubTargets keeps only the panel users the bot may mirror an add-on for:
// an account it manages (its own tag, or none at all — panelsync links adopted
// accounts by telegramId without tagging them) that carries a telegram id.
// A foreign tag means the account belongs to another system: never touch it.
func addSubTargets(users []remnawave.PanelUser) []remnawave.PanelUser {
	out := make([]remnawave.PanelUser, 0, len(users))
	for i := range users {
		u := users[i]
		if u.TelegramID <= 0 || !addSubTagOK(u.Tag) {
			continue
		}
		out = append(out, u)
	}
	return out
}

// addSubTagOK — учётку ведёт бот: его тег или никакого. Чужой тег и тег
// доп-подписки сюда не проходят.
func addSubTagOK(tag string) bool {
	return tag == "" || tag == remnawave.BotTag
}

// cabinetIDByName — номер аккаунта кабинета из имени, которое бот дал его
// учётке (tg_<отрицательный номер>).
func cabinetIDByName(username string) (int64, bool) {
	rest, ok := strings.CutPrefix(username, "tg_-")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt("-"+rest, 10, 64)
	if err != nil || id >= 0 || username != "tg_"+strconv.FormatInt(id, 10) {
		return 0, false
	}
	return id, true
}

// addSubCabinetCandidates — учётки без telegramId, которые могут принадлежать
// аккаунту кабинета по почте: с именем, которое даёт бот, или с почтой.
// Истёкшие не берутся.
func addSubCabinetCandidates(users []remnawave.PanelUser) []remnawave.PanelUser {
	var out []remnawave.PanelUser
	for i := range users {
		u := users[i]
		// Доп-подписка несёт почту основной учётки, но аккаунту не учётка.
		if u.TelegramID > 0 || u.Tag == remnawave.BotTagAdd {
			continue
		}
		if t, err := time.Parse(time.RFC3339, u.ExpireAt); err == nil && !t.After(time.Now().UTC()) {
			continue
		}
		if _, byName := cabinetIDByName(u.Username); !byName && u.Email == "" {
			continue
		}
		out = append(out, u)
	}
	return out
}

// cabinetAccountIDs — аккаунты кабинета, у которых среди кандидатов есть
// учётка. Сама учётка здесь не выбирается: её потом находит тот же поиск, что
// и при покупке, а здесь только решается, за кем в панель стоит идти.
func (a *App) cabinetAccountIDs(ctx context.Context, candidates []remnawave.PanelUser) ([]int64, error) {
	st := a.storeRef()
	if st == nil {
		return nil, nil
	}
	seen := map[int64]bool{}
	var out []int64
	for i := range candidates {
		id, byName := cabinetIDByName(candidates[i].Username)
		if byName {
			// Учётка с именем бота без аккаунта в базе — сирота: аккаунт удалён
			// или переехал на telegram id.
			acc, err := st.GetUser(ctx, id)
			if err != nil {
				return nil, err
			}
			if acc == nil {
				continue
			}
		} else {
			wu, err := st.GetWebUserByEmail(ctx, model.NormalizeEmail(candidates[i].Email))
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, err
			}
			// Только подтверждённая почта — как в поиске учётки при покупке.
			if wu == nil || wu.VerifiedAt == "" || wu.TgID >= 0 {
				continue
			}
			id = wu.TgID
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, nil
}

// collectAddSubTargets reads the whole user list BEFORE anything is written.
// The backfill creates (and, when migrating, deletes) panel users, which shifts
// an offset-paginated list under its own feet and would skip entries. Вторым
// списком идут учётки без telegramId — кандидаты в учётки аккаунтов кабинета.
func (a *App) collectAddSubTargets(ctx context.Context, panel *remnawave.Client) (targets, cabinet []remnawave.PanelUser, err error) {
	for start := 0; ; start += addSubBackfillPage {
		users, total, err := panel.ListUsersPage(ctx, start, addSubBackfillPage)
		if err != nil {
			return nil, nil, err
		}
		if len(users) == 0 {
			return targets, cabinet, nil
		}
		targets = append(targets, addSubTargets(users)...)
		cabinet = append(cabinet, addSubCabinetCandidates(users)...)
		if start+len(users) >= total {
			return targets, cabinet, nil
		}
	}
}

// addSubBackfill mirrors the add-on onto every active bot-owned user. Traffic is
// never reset here: a backfill is not a renewal. Expired accounts and add-on
// users themselves are skipped inside the panel client.
func (a *App) addSubBackfill(ctx context.Context, panel *remnawave.Client, opt remnawave.AddSubOptions) (st addSubStats) {
	targets, candidates, err := a.collectAddSubTargets(ctx, panel)
	if err != nil {
		st.err = err
		return st
	}
	cabinet, err := a.cabinetAccountIDs(ctx, candidates)
	if err != nil {
		st.err = err
		return st
	}
	// Свежий список сквадов — один раз перед обходом, дальше его держит кэш
	// клиента панели: сквад, удалённый перед самым запуском, уже учтён.
	_ = panel.LiveSquads(ctx)
	for i := range targets {
		if ctx.Err() != nil {
			st.err = ctx.Err()
			return st
		}
		a.addSubBackfillUser(ctx, panel, opt, targets[i], &st)
		if !addSubPause(ctx) {
			st.err = ctx.Err()
			return st
		}
	}
	for _, id := range cabinet {
		if ctx.Err() != nil {
			st.err = ctx.Err()
			return st
		}
		main, ferr := panel.FindByTelegramID(ctx, id)
		switch {
		case ferr != nil:
			st.failed++
			a.log.Warn("addsub: backfill", "tg_id", id, "err", ferr)
		case main != nil && main.TelegramID <= 0:
			// Учётка с telegramId уже пройдена по списку панели. Тег не
			// проверяется: учётку связал с аккаунтом сам бот, и покупка ведёт
			// её так же. Номер аккаунта берётся из базы бота: в панели его нет.
			main.TelegramID = id
			a.addSubBackfillUser(ctx, panel, opt, *main, &st)
		}
		if !addSubPause(ctx) {
			st.err = ctx.Err()
			return st
		}
	}
	return st
}

// addSubPause выдерживает паузу между пользователями; false — обход прерван.
func addSubPause(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(addSubBackfillPause):
		return true
	}
}

// addSubBackfillUser создаёт или обновляет доп-подписку одного пользователя.
func (a *App) addSubBackfillUser(ctx context.Context, panel *remnawave.Client, opt remnawave.AddSubOptions, u remnawave.PanelUser, st *addSubStats) {
	// Трафик и сквады — те, что проданы сделкой пользователя, иначе общие.
	// Сделка без опции получает её, если у тарифа она не выключена.
	snap, trial := a.addSubDeal(ctx, u.TelegramID)
	if trial && !a.trialAddSubOn() {
		return
	}
	granted := false
	if !snap.AddSubSold() {
		if opt.OnlyExisting {
			return
		}
		byPlan, gerr := a.addSubByPlan(ctx, snap)
		if gerr != nil {
			st.failed++
			a.log.Warn("addsub: backfill", "user", u.Username, "err", gerr)
			return
		}
		if byPlan == nil {
			return
		}
		snap, granted = byPlan, true
	}
	uopt := opt
	// На триале действуют общие условия, даже если осталась прошлая сделка.
	if !trial && applyAddSubSnap(&uopt, snap, addSubLiveCached(ctx, panel, snap)) {
		a.log.Warn("addsub: все сквады тарифа удалены в панели, взяты общие", "user", u.Username, "plan", snap.Code)
	}
	res, uerr := a.addSubBackfillUpsert(ctx, panel, uopt, u)
	if res.Done && granted {
		// Опция попадает в снимок только вместе с созданной доп-подпиской:
		// истёкшей подписке она не создаётся, и считать её проданной рано.
		// Созданная при частичном сбое — уже создана, отметка нужна и ей.
		if gerr := a.grantAddSub(ctx, u.TelegramID, snap); gerr != nil && uerr == nil {
			uerr = gerr
		}
	}
	switch {
	case uerr != nil:
		st.failed++
		a.log.Warn("addsub: backfill", "user", u.Username, "err", uerr)
	case res.Done:
		st.ok++
	}
	// Counted only on a clean run, so a half-failed migration never shows
	// up as both renamed and failed.
	if uerr == nil && res.Migrated {
		st.migrated++
		a.log.Info("addsub: доп-подписка переведена на новое имя",
			"user", u.Username, "legacy", res.Legacy)
	}
}

// addSubBackfillUpsert доводит доп-подписку по свежей основной учётке, а не по
// списку, прочитанному в начале обхода: за время обхода её могли удалить или
// заблокировать, и старый снимок вернул бы доп-подписке активный статус или
// создал бы её заново. Чтение и запись идут под замком учёток человека — тем
// же, что у удаления и блокировки.
func (a *App) addSubBackfillUpsert(ctx context.Context, panel *remnawave.Client, opt remnawave.AddSubOptions, listed remnawave.PanelUser) (remnawave.AddSubUpsert, error) {
	lk := a.panelUserLock(listed.TelegramID)
	lk.Lock()
	defer lk.Unlock()
	fresh, err := panel.FindByTelegramID(ctx, listed.TelegramID)
	if err != nil {
		return remnawave.AddSubUpsert{}, err
	}
	// Учётки больше нет или под этим номером уже другая — обход её пропускает.
	if fresh == nil || fresh.Ref.Key() != listed.Ref.Key() {
		return remnawave.AddSubUpsert{}, nil
	}
	if fresh.TelegramID <= 0 {
		// Учётка аккаунта кабинета: номер аккаунта знает только бот.
		fresh.TelegramID = listed.TelegramID
	}
	return panel.UpsertAddSubForUser(ctx, *fresh, opt)
}

// addSubByPlan — сделка записана без доп-подписки (так бывает, когда покупка
// прошла при выключенной доп-подписке): снимок с опцией на сегодняшних
// условиях тарифа, а если тариф удалён — на общих. nil без ошибки — опция
// выключена у самого тарифа.
func (a *App) addSubByPlan(ctx context.Context, snap *model.PlanSnapshot) (*model.PlanSnapshot, error) {
	p, err := a.planByCode(ctx, snapCodeOr(snap, model.PlanCodeBase))
	if err != nil {
		return nil, err
	}
	if !a.planAddSubOn(p) {
		return nil, nil
	}
	out := *snap
	sold := true
	out.AddSub = &sold
	out.AddSubTrafficGB, out.AddSubSquads = planAddSubTerms(p)
	out.AddSubStrategy = p.AddSubStrategyOrDefault()
	return &out, nil
}

// grantAddSub записывает выданную опцию в снимок пользователя — иначе
// продление бонусом или разблокировка выключили бы только что созданную
// доп-подписку. granted — снимок, по которому она создана.
func (a *App) grantAddSub(ctx context.Context, tgID int64, granted *model.PlanSnapshot) error {
	st := a.storeRef()
	if st == nil {
		return nil
	}
	// Снимок пишется целиком: без замка выдачи запись затёрла бы сделку,
	// оплаченную между чтением и записью.
	lk := &a.finalizeUserLk[extLockIndex(strconv.FormatInt(tgID, 10))]
	lk.Lock()
	defer lk.Unlock()
	u, err := st.GetUser(ctx, tgID)
	if err != nil {
		return err
	}
	// Опция уже есть или сделка успела смениться — у новой свой ответ.
	if u == nil || u.Snapshot.AddSubSold() || planCodeOf(u.Snapshot) != planCodeOf(granted) {
		return nil
	}
	snap := *u.Snapshot
	snap.AddSub = granted.AddSub
	snap.AddSubTrafficGB, snap.AddSubSquads = granted.AddSubTrafficGB, granted.AddSubSquads
	snap.AddSubStrategy = granted.AddSubStrategy
	return st.SetUserSnapshot(ctx, tgID, &snap)
}

// addSubDeal — снимок последней сделки пользователя и идёт ли у него триал.
// Возвращённый триал без единой сделки — тоже триал, хотя бонусные дни и
// записывают такую подписку оплаченной.
func (a *App) addSubDeal(ctx context.Context, tgID int64) (*model.PlanSnapshot, bool) {
	st := a.storeRef()
	if st == nil {
		return nil, false
	}
	u, err := st.GetUser(ctx, tgID)
	if err != nil || u == nil {
		return nil, false
	}
	return u.Snapshot, u.NotifyKind == "trial" || (u.TrialResets > 0 && u.Snapshot == nil)
}

func (a *App) showAddSubSquads(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	a.mu.Lock()
	panel := a.panel
	activeInt := append([]string(nil), a.botCfg.AddSub.InternalSquads...)
	a.mu.Unlock()

	back := []models.InlineKeyboardButton{
		btn(i18n.T(lang, "btn.back"), "menu:addsub"),
		btn(i18n.T(lang, "btn.home"), "menu:home"),
	}
	if panel == nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "squads.no_panel"), [][]models.InlineKeyboardButton{back})
		return
	}
	intSquads, err := panel.ListSquads(ctx)
	if err != nil {
		a.sendPayKB(ctx, chatID, i18n.T(lang, "squads.err", err.Error()), [][]models.InlineKeyboardButton{back})
		return
	}
	live := panel.LiveSquads(ctx)

	rows, gone := squadPickRows(lang, live, intSquads, nil, squadPick{
		selInt: activeInt,
		intCB:  func(u string) string { return "addsub:int:" + u },
	})
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "squads.btn_refresh"), "addsub:refresh")})
	rows = append(rows, back)
	a.sendPayKB(ctx, chatID, i18n.T(lang, "addsub.squads_title", len(intSquads), len(activeInt))+goneSquadsHint(lang, gone), rows)
}

func (a *App) toggleAddSubInternal(ctx context.Context, chatID int64, uuid string) {
	if uuid == "" {
		return
	}
	live := a.liveSquads(ctx)
	a.mu.Lock()
	if a.botCfg != nil {
		a.botCfg.AddSub.InternalSquads, _ = pruneGoneSquads(live, toggleString(a.botCfg.AddSub.InternalSquads, uuid), "")
	}
	a.mu.Unlock()
	_ = a.saveBotConfig(ctx)
}
