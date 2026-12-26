package app

import (
	"context"
	"errors"
	"html"
	"slices"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

// «Мои сервисы»: человек отмечает сервисы и геобазы, а бот пишет, когда после
// очередной проверки на его серверах что-то изменилось.

const (
	// geoWatchPause — пауза между людьми: на каждого — запрос к панели и
	// сообщение.
	geoWatchPause = 50 * time.Millisecond
	// geoWatchNames — сколько серверов называть у одного изменения.
	geoWatchNames = 3
	// geoWatchAge — изменения старше этого уже не новость: бот был выключен.
	geoWatchAge = 48 * time.Hour
	// geoWatchFails — после скольких сбоев отложить рассылку до следующего
	// прохода: панель, скорее всего, не отвечает.
	geoWatchFails = 3
)

// geoCanWatch — уведомления включены, и человеку есть куда писать.
func (a *App) geoCanWatch(tgID int64) bool {
	cfg := a.geoCfg()
	return hasChat(tgID) && cfg.Enabled && !cfg.View.HideWatch
}

func (a *App) geoWatched(ctx context.Context, tgID int64) []string {
	st, ok := a.geoStore()
	if !ok {
		return nil
	}
	list, err := st.ListGeoWatch(ctx, tgID)
	if err != nil {
		a.log.Warn("геочек: сервисы пользователя", "err", err, "user", tgID)
	}
	return list
}

var errGeoWatch = errors.New("geocheck watch unavailable")

func (a *App) setGeoWatch(ctx context.Context, tgID int64, source string, on bool) error {
	st, ok := a.geoStore()
	if !ok || !a.geoCanWatch(tgID) {
		return errGeoWatch
	}
	if on && !a.geoMayWatch(ctx, source) {
		return errGeoWatch
	}
	if !a.enterWork() {
		return errRestoring
	}
	defer a.leaveWork()
	return st.SetGeoWatch(ctx, tgID, source, on, geoNow().UTC().Format(time.RFC3339))
}

func (a *App) flipGeoWatch(ctx context.Context, tgID int64, service string) {
	on := !slices.Contains(a.geoWatched(ctx, tgID), service)
	if err := a.setGeoWatch(ctx, tgID, service, on); err != nil {
		a.log.Warn("геочек: уведомления о сервисе", "err", err, "user", tgID)
	}
}

// MiniGeoWatch — то же для мини-аппа и кабинета.
func (a *App) MiniGeoWatch(ctx context.Context, tgID int64, service string, on bool) web.MiniActionDTO {
	if err := a.setGeoWatch(ctx, tgID, service, on); err != nil {
		return web.MiniActionDTO{Error: stripHTMLTags(a.clientErr(ctx, tgID, "геочек: уведомления", err))}
	}
	return web.MiniActionDTO{OK: true}
}

// geoWatchable — за чем можно следить: то, что показывает хоть один из включённых
// видов раздела.
func geoWatchable(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport) []geoSource {
	modes := cfg.ShownModes()
	servers := slices.Contains(modes, model.GeoModeServers)
	views := servers || slices.Contains(modes, model.GeoModeServices)
	return slices.DeleteFunc(geoSources(lang, cfg, reports), func(src geoSource) bool {
		inView := views && src.shown && !src.hidden && (servers || !src.base)
		return !inView && !geoOnScreen(cfg, src)
	})
}

// geoOnScreen — источник есть на включённом экране конструктора.
func geoOnScreen(cfg model.GeoCheckConfig, src geoSource) bool {
	return slices.ContainsFunc(cfg.View.Modes, func(m string) bool {
		s, ok := cfg.View.Screen(m)
		return ok && geoScreenAsks(s, src)
	})
}

func (a *App) geoMayWatch(ctx context.Context, source string) bool {
	return slices.ContainsFunc(geoWatchable(a.botLang(), a.geoCfg(), a.geoReports(ctx)), func(s geoSource) bool { return s.id == source })
}

// geoWatchList — «Мои сервисы»: источники, которые что-то знают о серверах
// человека, и отметки. nil — следить нельзя.
func (a *App) geoWatchList(ctx context.Context, tgID int64, lang string, servers []geoServer) []web.MiniGeoWatchDTO {
	if !a.geoCanWatch(tgID) {
		return nil
	}
	cfg, reports := a.geoCfg(), a.geoReports(ctx)
	b, watched := newGeoWideBoard(lang, cfg, reports, servers), a.geoWatched(ctx, tgID)
	var out []web.MiniGeoWatchDTO
	for _, src := range geoWatchable(lang, cfg, reports) {
		if !slices.ContainsFunc(b.cells, func(cells map[string]geoSvcCell) bool { _, ok := cells[src.id]; return ok }) {
			continue
		}
		dto := web.MiniGeoWatchDTO{On: slices.Contains(watched, src.id)}
		dto.ID = src.id
		dto.Icon, dto.Name = splitIcon(src.title)
		out = append(out, dto)
	}
	return out
}

// geoWatchButton — «Сообщать об изменениях» для источника; data — действие
// кнопки. nil — следить нельзя.
func (a *App) geoWatchButton(ctx context.Context, chatID int64, id, data string) []models.InlineKeyboardButton {
	lang := a.lang(chatID)
	if len(data) > cbMaxLen || !a.geoCanWatch(chatID) || !a.geoMayWatch(ctx, id) {
		return nil
	}
	label := "geo.watch_on"
	if slices.Contains(a.geoWatched(ctx, chatID), id) {
		label = "geo.watch_off"
	}
	return []models.InlineKeyboardButton{btn(i18n.T(lang, label), data)}
}

// showGeoWatch — «Мои сервисы»: за чем следить.
func (a *App) showGeoWatch(ctx context.Context, chatID int64) {
	servers, ok := a.geoEnter(ctx, chatID)
	if !ok {
		return
	}
	lang := a.lang(chatID)
	var buttons []models.InlineKeyboardButton
	for _, s := range a.geoWatchList(ctx, chatID, lang, servers) {
		if data := cbGeo + ":wt:" + s.ID; len(data) <= cbMaxLen {
			buttons = append(buttons, btn(geoMark(s.On)+strings.TrimSpace(s.Icon+" "+s.Name), data))
		}
	}
	a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "geo.watch_list", a.geoCfg().Days),
		append(geoPairs(buttons), navBack(lang, cbGeo+":list")))
}

// geoWatchLines — что изменилось у источника на серверах человека: was и now —
// серверы до изменений и сейчас.
func geoWatchLines(was, now geoBoard, id string) []string {
	// Серверы с одним и тем же изменением называются в одной строке.
	type line struct {
		key   string
		rest  []any
		names []string
	}
	var lines []line
	add := func(name, key string, rest ...any) {
		at := slices.IndexFunc(lines, func(l line) bool { return l.key == key && slices.Equal(l.rest, rest) })
		if at < 0 {
			at = len(lines)
			lines = append(lines, line{key: key, rest: rest})
		}
		lines[at].names = append(lines[at].names, name)
	}
	// Сравниваются итоги под названием сервера: выходов у него бывает несколько,
	// и «не работает» у одного из них — ещё не «не работает».
	before, list := was.service(id), now.service(id)
	worse := false
	for _, state := range []string{model.GeoStateYes, model.GeoStatePartial, model.GeoStateNo} {
		for i, n := range list {
			if n.state != state || before[i].state == state {
				continue
			}
			worse = worse || state != model.GeoStateYes
			switch state {
			case model.GeoStateYes:
				add(n.name, "geo.w_back")
			case model.GeoStatePartial:
				add(n.name, "geo.w_partial", html.EscapeString(n.note))
			case model.GeoStateNo:
				add(n.name, "geo.w_lost")
			}
		}
	}
	// Там, где сервис не работает, его страна ничего не значит.
	works := func(i int) bool { return now.cell(i, id).state != model.GeoStateNo }
	had, has := was.countriesBy(id, works), now.countriesBy(id, works)
	for _, n := range list {
		if x, y := had[n.name], has[n.name]; !slices.Equal(x, y) {
			add(n.name, "geo.w_country", now.countryNames(x), now.countryNames(y))
		}
	}

	var out []string
	for _, l := range lines {
		args := append([]any{html.EscapeString(now.name(id)), html.EscapeString(geoTitle(l.names, geoWatchNames))}, l.rest...)
		out = append(out, i18n.T(now.lang, l.key, args...))
	}
	if worse {
		if advice := now.advice(list, true); advice != "" {
			out = append(out, advice)
		}
	}
	return out
}

// countriesBy — какие страны видит источник на выходах, которые прошли in:
// название сервера → коды по алфавиту.
func (b geoBoard) countriesBy(id string, in func(i int) bool) map[string][]string {
	out := map[string][]string{}
	for i, s := range b.servers {
		code := b.cell(i, id).country
		if code == "" || !in(i) {
			continue
		}
		for _, name := range s.names() {
			if !slices.Contains(out[name], code) {
				out[name] = append(out[name], code)
				slices.Sort(out[name])
			}
		}
	}
	return out
}

func (b geoBoard) countryNames(codes []string) string {
	names := make([]string, 0, len(codes))
	for _, code := range codes {
		names = append(names, html.EscapeString(geoCountryLabel(b.lang, code)))
	}
	return strings.Join(names, ", ")
}

// geoWatchText — что изменилось на серверах человека; "" — ничего. Сравнивается
// то, что показывается: изменение выключенной строки человеку не видно.
func geoWatchText(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport, servers []geoServer, changed geoChanges) string {
	before, after := slices.Clone(servers), slices.Clone(servers)
	for i, s := range servers {
		before[i].report = geoPatch(s.report, changed[s.exit], func(c model.GeoChange) model.GeoAnswer { return c.Was })
		after[i].report = geoPatch(s.report, changed[s.exit], func(c model.GeoChange) model.GeoAnswer { return c.Now })
	}
	title := i18n.T(lang, "geo.w_title")
	text, left := title, 0
	for _, src := range geoWatchable(lang, cfg, reports) {
		if !changed.touch(src.id) {
			continue
		}
		// Блоки из «Что показывать» действуют везде, кроме экранов конструктора.
		board := newGeoBoard
		if geoOnScreen(cfg, src) {
			board = newGeoWideBoard
		}
		lines := geoWatchLines(board(lang, cfg, reports, before), board(lang, cfg, reports, after), src.id)
		if len(lines) == 0 {
			continue
		}
		next := text + "\n\n" + strings.Join(lines, "\n")
		if left > 0 || geoTextLen(next) > geoTextMax {
			left++
			continue
		}
		text = next
	}
	switch {
	case text == title:
		return ""
	case left > 0:
		text += "\n\n" + i18n.T(lang, "geo.svc_more", left)
	}
	return text
}

// geoNotifyWatchers сообщает об изменениях из ещё не разосланных проверок: одно
// сообщение на человека. Проверки отмечаются разосланными, когда сообщено всем;
// до этого рассылка продолжается со следующим проходом.
func (a *App) geoNotifyWatchers(ctx context.Context) {
	st, ok := a.geoStore()
	if !ok || a.panelClient() == nil {
		return
	}
	points, err := st.UnsentGeoPoints(ctx)
	if err != nil {
		a.log.Warn("геочек: что разослать", "err", err)
		return
	}
	if len(points) == 0 {
		return
	}
	upTo := points[len(points)-1].CheckedAt
	if a.geoTellAll(ctx, st, points, upTo) {
		a.geoWrite(func() error { return st.MarkGeoSent(ctx, upTo) })
	}
}

// geoTellAll — рассылка по проверкам points; false — сообщено не всем.
func (a *App) geoTellAll(ctx context.Context, st geoStore, points []model.GeoPoint, upTo string) (done bool) {
	cfg := a.geoCfg()
	if !cfg.Enabled || cfg.View.HideWatch {
		return true
	}
	oldest := geoNow().Add(-geoWatchAge).UTC().Format(time.RFC3339)
	points = slices.DeleteFunc(points, func(p model.GeoPoint) bool { return p.CheckedAt < oldest || len(p.Changes) == 0 })
	if len(points) == 0 {
		return true
	}
	watchers, err := st.GeoWatchers(ctx)
	if err != nil {
		a.log.Warn("геочек: кому сообщить", "err", err)
		return false
	}
	failed := 0
	for tgID, seen := range watchers {
		changed := geoFold(points, seen)
		if len(changed) == 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(geoWatchPause):
		}
		if a.paused() {
			return false
		}
		if !a.geoTell(ctx, st, cfg, tgID, changed, upTo) {
			if failed++; failed == geoWatchFails {
				return false
			}
		}
	}
	return failed == 0
}

// geoTell — сообщение одному человеку; false — его серверы не узнать, попробуем
// позже. Отметка пишется до отправки: не записавшись, она повторяла бы сообщение
// с каждым проходом.
func (a *App) geoTell(ctx context.Context, st geoStore, cfg model.GeoCheckConfig, tgID int64, changed geoChanges, upTo string) bool {
	u, err := a.storeRef().GetUser(ctx, tgID)
	var servers []geoServer
	if err == nil && u != nil && !u.Blocked {
		servers, _, err = a.geoUserServers(ctx, tgID)
	}
	if err != nil {
		a.log.Warn("геочек: серверы для уведомления", "err", err, "user", tgID)
		return false
	}
	if !a.geoWrite(func() error { return st.SetGeoSeen(ctx, tgID, upTo) }) {
		return false
	}
	lang := a.lang(tgID)
	if text := geoWatchText(lang, cfg, a.geoReports(ctx), servers, changed); text != "" {
		a.notifyKB(ctx, tgID, text, [][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.geocheck"), cbGeo+":list")}, {btn(i18n.T(lang, "geo.btn_watch"), cbGeo+":wl")}})
	}
	return true
}
