package app

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

// Грейс после окончания оплаченного срока. Бот сам переводит истёкшую учётку
// в грейс: продлевает её на несколько дней с условиями грейса (сквад, трафик,
// устройства), запоминая прежние параметры. По концу грейса прежние параметры
// возвращаются и учётка истекает как обычно. Покупка во время грейса
// считается от сегодня, а не от конца грейса, и тоже возвращает прежние
// параметры там, где тариф своих не задаёт.
//
// Истечение бот узнаёт по вебхуку панели (user.expired) и, на случай если
// вебхука нет или он потерялся, своим проходом по базе.

const (
	graceFirstDelay = time.Minute
	graceTick       = 2 * time.Minute
	// graceWindow — сколько после окончания оплаченного срока проход ещё
	// ловит истечение сам: дольше бот мог лежать, а вебхук — потеряться.
	graceWindow = 72 * time.Hour
	// graceRecheck — как часто спрашивать панель о кандидате, чей срок в
	// панели ещё идёт (его продлили мимо бота).
	graceRecheck = 30 * time.Minute
	// graceKeepEnded — сколько хранить строку завершённого грейса.
	graceKeepEnded = 30 * 24 * time.Hour
	// graceTol — допуск сравнения сроков: панель хранит миллисекунды.
	graceTol = 5 * time.Second
	// gracePace — пауза между запросами к панели внутри прохода.
	gracePace = 100 * time.Millisecond
)

const graceGiB = int64(1024 * 1024 * 1024)

func (a *App) graceCfg() model.GraceConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil {
		return model.GraceConfig{}
	}
	return a.botCfg.Grace
}

func (a *App) graceLock(tgID int64) *sync.Mutex {
	return &a.graceLk[extLockIndex(strconv.FormatInt(tgID, 10))]
}

// graceSame — два срока совпадают с точностью до graceTol.
func graceSame(x, y string) bool {
	tx, ex := time.Parse(time.RFC3339, x)
	ty, ey := time.Parse(time.RFC3339, y)
	if ex != nil || ey != nil {
		return x == y
	}
	d := tx.Sub(ty)
	return d <= graceTol && d >= -graceTol
}

func (a *App) RunGrace(ctx context.Context) {
	afterThenEvery(ctx, graceFirstDelay, graceTick, func() { a.graceOnce(ctx) })
}

func (a *App) graceOnce(ctx context.Context) {
	if !a.enterWork() {
		return
	}
	defer a.leaveWork()
	// После восстановления базы сроки в ней старые, пока не сверены с панелью.
	if a.restoreSyncPending() {
		return
	}
	st := a.storeRef()
	if st == nil || a.panelClient() == nil {
		return
	}
	rows, err := st.ListGraces(ctx)
	if err != nil {
		a.log.Warn("грейс: список", "err", err)
		return
	}
	now := time.Now().UTC()
	known := make(map[int64]*model.GraceState, len(rows))
	for i := range rows {
		g := &rows[i]
		known[g.TelegramID] = g
		if !g.Active() {
			continue
		}
		// Панель спрашиваем, когда грейс истёк, а о ручной правке срока —
		// не чаще graceRecheck: иначе каждый проход стоил бы запроса на
		// каждого в грейсе.
		key := graceCheckKey(g.TelegramID)
		if until, err := time.Parse(time.RFC3339, g.GraceUntil); err == nil && now.Before(until) {
			if next, ok := a.graceNext.Load(key); ok && now.Before(next.(time.Time)) {
				continue
			}
		}
		if a.paused() {
			return
		}
		a.graceNext.Store(key, now.Add(graceRecheck))
		a.graceCheck(ctx, g.TelegramID)
		pace(ctx)
	}
	_ = st.PurgeEndedGraces(ctx, now.Add(-graceKeepEnded).Format(time.RFC3339))

	cfg := a.graceCfg()
	if !cfg.Enabled || !cfg.Valid() {
		return
	}
	users, err := st.GraceCandidates(ctx)
	if err != nil {
		a.log.Warn("грейс: кандидаты", "err", err)
		return
	}
	for i := range users {
		u := &users[i]
		exp, err := time.Parse(time.RFC3339, u.SubExpireAt)
		if err != nil || exp.After(now) || exp.Before(now.Add(-graceWindow)) || remnawave.IsEternal(u.SubExpireAt) {
			continue
		}
		// Строка грейса есть: новый грейс — только за новый оплаченный срок,
		// который начался после прежнего грейса.
		if g := known[u.TelegramID]; g != nil {
			if started, err := time.Parse(time.RFC3339, g.StartedAt); err != nil || !exp.After(started) {
				continue
			}
		}
		if next, ok := a.graceNext.Load(u.TelegramID); ok && now.Before(next.(time.Time)) {
			continue
		}
		if a.paused() {
			return
		}
		if started, _ := a.graceTryStart(ctx, u.TelegramID); !started {
			a.graceNext.Store(u.TelegramID, now.Add(graceRecheck))
		}
		pace(ctx)
	}
}

// graceCheckKey — ключ graceNext для проверки идущего грейса (у кандидатов
// ключ — сам tg id).
type graceCheckKey int64

func pace(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(gracePace):
	}
}

// graceTryStart переводит истёкшую учётку в грейс. inGrace — человек в
// грейсе (уже был или только что ушёл в него): тогда «подписка истекла» ему
// не пишут.
func (a *App) graceTryStart(ctx context.Context, tgID int64) (started, inGrace bool) {
	cfg := a.graceCfg()
	st, panel := a.storeRef(), a.panelClient()
	if tgID == 0 || st == nil || panel == nil {
		return false, false
	}
	lk := a.graceLock(tgID)
	lk.Lock()
	defer lk.Unlock()

	g, err := st.GetGrace(ctx, tgID)
	if err != nil {
		return false, false
	}
	if g.Active() {
		// Панель отметила истечение самого грейса раньше прохода бота:
		// грейс завершается здесь же, и человеку пишут «подписка истекла».
		if until, err := time.Parse(time.RFC3339, g.GraceUntil); err == nil && !time.Now().Before(until.Add(-graceTol)) {
			if a.graceCheckLocked(ctx, g) {
				return false, false
			}
		}
		return false, true
	}
	if !cfg.Enabled || !cfg.Valid() {
		return false, false
	}
	u, err := st.GetUser(ctx, tgID)
	if err != nil || u == nil || u.Blocked || u.NotifyKind == "trial" || u.SubExpireAt == "" {
		return false, false
	}
	// Трафик-тариф бессрочный: грейса у него нет.
	if u.Snapshot.IsTraffic() || remnawave.IsEternal(u.SubExpireAt) {
		return false, false
	}
	pu, err := panel.OwnedUser(ctx, tgID)
	if err != nil || pu == nil || pu.Tag == remnawave.BotTagAdd || pu.Status == "DISABLED" || remnawave.IsEternal(pu.ExpireAt) {
		return false, false
	}
	now := time.Now().UTC()
	exp, err := time.Parse(time.RFC3339, pu.ExpireAt)
	if err != nil || (exp.After(now.Add(graceTol)) && pu.Status != "EXPIRED") {
		return false, false
	}
	if g != nil {
		// Истёк сам грейс — нового не будет.
		if graceSame(pu.ExpireAt, g.GraceUntil) {
			return false, false
		}
		_ = st.DeleteGrace(ctx, tgID)
	}

	until := now.Add(time.Duration(cfg.Days) * 24 * time.Hour).Truncate(time.Second)
	orig := model.GraceParams{Traffic: pu.TrafficLimit, Strategy: pu.Strategy, HWID: pu.DeviceLimitRaw}
	applied := model.GraceParams{Traffic: int64(cfg.TrafficGB) * graceGiB, Strategy: cfg.Strategy}
	fields := map[string]any{
		"status":               "ACTIVE",
		"expireAt":             until.Format(time.RFC3339),
		"trafficLimitBytes":    applied.Traffic,
		"trafficLimitStrategy": applied.Strategy,
	}
	live := panel.LiveSquadsCached(ctx)
	// Сквады меняются, только если прежние известны: иначе их нечем вернуть.
	if cfg.InternalSquad != "" && pu.InternalSquadsKnown && !live.IntGone(cfg.InternalSquad) {
		orig.Squads, orig.SquadsSet = slices.Clone(pu.InternalSquads), true
		applied.Squads, applied.SquadsSet = []string{cfg.InternalSquad}, true
		fields["activeInternalSquads"] = applied.Squads
	}
	if cfg.ExternalSquad != "" && pu.ExternalSquad != nil && !live.ExtGone(cfg.ExternalSquad) {
		orig.ExtSquad, orig.ExtSet = *pu.ExternalSquad, true
		applied.ExtSquad, applied.ExtSet = cfg.ExternalSquad, true
		fields["externalSquadUuid"] = cfg.ExternalSquad
	}
	if cfg.DeviceLimit > 0 {
		hw := cfg.DeviceLimit
		orig.HWIDSet = true
		applied.HWID, applied.HWIDSet = &hw, true
		fields["hwidDeviceLimit"] = hw
	}
	g = &model.GraceState{
		TelegramID: tgID,
		PaidExpire: pu.ExpireAt,
		GraceUntil: until.Format(time.RFC3339),
		Orig:       orig,
		Applied:    applied,
		StartedAt:  now.Format(time.RFC3339),
	}
	// Строка пишется до правки панели: сбой между ними оставил бы учётку в
	// грейсе без памяти о прежних параметрах.
	if err := st.SaveGrace(ctx, g); err != nil {
		a.log.Warn("грейс: запись", "tg_id", tgID, "err", err)
		return false, false
	}
	if _, err := panel.PatchUser(ctx, pu.Ref, fields); err != nil {
		// Ответ мог потеряться после того, как панель приняла правку.
		if chk, cerr := panel.OwnedUser(ctx, tgID); cerr == nil && chk != nil && graceSame(chk.ExpireAt, g.GraceUntil) {
			a.log.Warn("грейс: ответ панели потерян, правка применена", "tg_id", tgID, "err", err)
		} else {
			_ = st.DeleteGrace(ctx, tgID)
			a.log.Warn("грейс: панель", "tg_id", tgID, "err", err)
			return false, false
		}
	}
	// Лимит трафика на грейс отсчитывается с нуля.
	if applied.Traffic > 0 {
		if err := panel.ResetTraffic(ctx, pu.Ref); err != nil {
			a.log.Warn("грейс: сброс трафика", "tg_id", tgID, "err", err)
		}
	}
	a.graceNext.Delete(tgID)
	a.invalidateSubCache(tgID)
	a.log.Info("грейс начат", "tg_id", tgID, "until", g.GraceUntil)
	a.graceNotify(ctx, tgID, cfg.Days, g.GraceUntil)
	return true, true
}

// graceNotify — общее уведомление о начале грейса.
func (a *App) graceNotify(ctx context.Context, tgID int64, days int, until string) {
	if tgID <= 0 {
		return
	}
	lang := a.lang(tgID)
	buy := "menu:buy"
	if planCodeOf(a.userSnapshot(ctx, tgID)) != "" {
		buy = "menu:renew"
	}
	text, rows := a.expiryNotice(ctx, tgID, lang, i18n.T(lang, "grace.started", days, formatExpire(until, lang)), buy)
	a.notifyKB(ctx, tgID, text, rows)
}

// graceCheck завершает грейс, когда вышел его срок или срок учётки поменяли
// в панели.
func (a *App) graceCheck(ctx context.Context, tgID int64) {
	st, panel := a.storeRef(), a.panelClient()
	if st == nil || panel == nil {
		return
	}
	lk := a.graceLock(tgID)
	lk.Lock()
	defer lk.Unlock()
	g, err := st.GetGrace(ctx, tgID)
	if err != nil || !g.Active() {
		return
	}
	a.graceCheckLocked(ctx, g)
}

// graceCheckLocked — graceCheck под уже взятым graceLock. true — грейс
// завершён (или учётки больше нет).
func (a *App) graceCheckLocked(ctx context.Context, g *model.GraceState) bool {
	st, panel := a.storeRef(), a.panelClient()
	if st == nil || panel == nil {
		return false
	}
	tgID := g.TelegramID
	pu, err := panel.OwnedUser(ctx, tgID)
	if err != nil {
		return false
	}
	if pu == nil {
		// Учётки больше нет — возвращать нечего.
		_ = st.DeleteGrace(ctx, tgID)
		a.logGraceOutcome(ctx, g, model.GraceGone)
		return true
	}
	now := time.Now().UTC()
	changed := !graceSame(pu.ExpireAt, g.GraceUntil)
	until, _ := time.Parse(time.RFC3339, g.GraceUntil)
	if !changed && now.Before(until) && pu.Status != "EXPIRED" {
		return false
	}
	patch := graceRestorePatch(g, pu, graceGrantSet{})
	if len(patch) > 0 {
		if _, err := panel.PatchUser(ctx, pu.Ref, patch); err != nil {
			a.log.Warn("грейс: возврат параметров", "tg_id", tgID, "err", err)
			return false
		}
	}
	if a.graceCfg().ResetTrafficExit {
		if err := panel.ResetTraffic(ctx, pu.Ref); err != nil {
			a.log.Warn("грейс: сброс трафика на выходе", "tg_id", tgID, "err", err)
		}
	}
	a.invalidateSubCache(tgID)
	// Срок поменяли и он идёт — грейс просто закончен; иначе строка остаётся,
	// чтобы истечение самого грейса не начало его заново.
	if changed && panelSubAlive(pu.ExpireAt) {
		_ = st.DeleteGrace(ctx, tgID)
		a.logGraceOutcome(ctx, g, model.GraceChanged)
		a.log.Info("грейс завершён: срок изменён", "tg_id", tgID)
		return true
	}
	// Срок срезали в прошлое — это тоже конец грейса: запоминаем новый срок,
	// чтобы его истечение не начало грейс заново.
	if changed {
		g.GraceUntil = pu.ExpireAt
	}
	g.EndedAt = now.Format(time.RFC3339)
	_ = st.SaveGrace(ctx, g)
	a.logGraceOutcome(ctx, g, model.GraceExpired)
	a.log.Info("грейс завершён по сроку", "tg_id", tgID)
	return true
}

// graceGrantSet — какие поля учётки только что задала выдача срока: их грейс
// не возвращает.
type graceGrantSet struct {
	squads, ext, traffic, strategy, hwid bool
}

func grantSetOf(l remnawave.UserLimits) graceGrantSet {
	return graceGrantSet{
		squads:   len(l.InternalSquads) > 0,
		ext:      l.ExternalSquad != "",
		traffic:  l.TrafficSet || l.TrafficBytes > 0,
		strategy: l.Strategy != "",
		hwid:     l.DeviceLimit > 0,
	}
}

// graceRestorePatch — правка, возвращающая учётке параметры до грейса. Поле,
// которое за грейс поменяли в панели (не совпадает с выставленным грейсом),
// и поле, заданное выдачей срока, не трогаются.
func graceRestorePatch(g *model.GraceState, pu *remnawave.PanelUser, set graceGrantSet) map[string]any {
	patch := map[string]any{}
	if g.Applied.SquadsSet && !set.squads && pu.InternalSquadsKnown {
		cur := pu.InternalSquads
		if sameSquads(cur, g.Applied.Squads) {
			patch["activeInternalSquads"] = nonNilSquads(g.Orig.Squads)
		} else if rest := withoutSquads(cur, g.Applied.Squads); len(rest) > 0 && len(rest) != len(cur) {
			// К скваду грейса добавили свои — сквад грейса убирается, свои
			// остаются.
			patch["activeInternalSquads"] = rest
		}
	}
	if g.Applied.ExtSet && !set.ext && pu.ExternalSquad != nil && *pu.ExternalSquad == g.Applied.ExtSquad {
		if g.Orig.ExtSquad == "" {
			patch["externalSquadUuid"] = nil
		} else {
			patch["externalSquadUuid"] = g.Orig.ExtSquad
		}
	}
	if !set.traffic && pu.TrafficLimit == g.Applied.Traffic {
		patch["trafficLimitBytes"] = g.Orig.Traffic
	}
	if !set.strategy && pu.Strategy == g.Applied.Strategy && g.Orig.Strategy != "" {
		patch["trafficLimitStrategy"] = g.Orig.Strategy
	}
	if g.Applied.HWIDSet && !set.hwid && sameIntPtr(pu.DeviceLimitRaw, g.Applied.HWID) {
		patch["hwidDeviceLimit"] = g.Orig.HWID
	}
	return patch
}

func sameSquads(a, b []string) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

func withoutSquads(cur, drop []string) []string {
	out := make([]string, 0, len(cur))
	for _, s := range cur {
		if !slices.Contains(drop, s) {
			out = append(out, s)
		}
	}
	return out
}

func nonNilSquads(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func sameIntPtr(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// graceForGrant — идущий грейс человека перед выдачей срока. Вызывающий
// держит graceLock: выдача и конец грейса не перемежаются.
func (a *App) graceForGrant(ctx context.Context, tgID int64) *model.GraceState {
	st := a.storeRef()
	if st == nil {
		return nil
	}
	g, err := st.GetGrace(ctx, tgID)
	if err != nil || !g.Active() {
		return nil
	}
	return g
}

// graceAfterGrant завершает грейс после выдачи срока: возвращает параметры,
// которых выдача не задала, и сбрасывает трафик, если выдача его не
// сбросила. Вызывающий держит graceLock.
func (a *App) graceAfterGrant(ctx context.Context, panel *remnawave.Client, g *model.GraceState, limits remnawave.UserLimits, trafficReset bool) {
	st := a.storeRef()
	if g == nil || panel == nil || st == nil {
		return
	}
	pu, err := panel.OwnedUser(ctx, g.TelegramID)
	if err == nil && pu != nil {
		if patch := graceRestorePatch(g, pu, grantSetOf(limits)); len(patch) > 0 {
			if _, err := panel.PatchUser(ctx, pu.Ref, patch); err != nil {
				a.log.Warn("грейс: возврат параметров после выдачи", "tg_id", g.TelegramID, "err", err)
			}
		}
		if !trafficReset && a.graceCfg().ResetTrafficExit {
			if err := panel.ResetTraffic(ctx, pu.Ref); err != nil {
				a.log.Warn("грейс: сброс трафика после выдачи", "tg_id", g.TelegramID, "err", err)
			}
		}
	}
	_ = st.DeleteGrace(ctx, g.TelegramID)
	a.logGraceOutcome(ctx, g, model.GraceGranted)
	a.log.Info("грейс завершён выдачей срока", "tg_id", g.TelegramID)
}
