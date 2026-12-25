package app

import (
	"context"
	"errors"
	"html"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

// «Мои сервисы»: человек отмечает сервисы, а бот пишет, когда после очередной
// проверки на его серверах что-то изменилось.

const (
	// geoWatchPause — пауза между людьми: на каждого — запрос к панели и
	// сообщение.
	geoWatchPause = 50 * time.Millisecond
	// geoWatchNames — сколько серверов называть у одного изменения.
	geoWatchNames = 3
)

// geoChanges — что изменилось за проход: нода → сервис → новое состояние.
type geoChanges map[string]map[string]string

// geoKnown — сервисы отчёта, чьё состояние известно, без настроек показа.
func geoKnown(r model.GeoReport) map[string]string {
	out := map[string]string{}
	for id, c := range geoCells(model.GeoCheckConfig{Blocks: model.GeoBlocks}, r) {
		if c.state != "" && c.state != model.GeoStateUnknown {
			out[id] = c.state
		}
	}
	return out
}

// geoRemember переносит в новый отчёт последние известные состояния сервисов и
// возвращает те, что изменились с прошлого раза.
func geoRemember(prev model.GeoReport, report *model.GeoReport) map[string]string {
	report.Last = maps.Clone(prev.Last)
	if report.Last == nil {
		report.Last = geoKnown(prev)
	}
	changed := map[string]string{}
	for id, state := range geoKnown(*report) {
		if was := report.Last[id]; was != "" && was != state {
			changed[id] = state
		}
		report.Last[id] = state
	}
	return changed
}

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

func (a *App) setGeoWatch(ctx context.Context, tgID int64, service string, on bool) error {
	st, ok := a.geoStore()
	if !ok || !a.geoCanWatch(tgID) {
		return errGeoWatch
	}
	if on && !slices.Contains(geoCheckable(a.botLang(), a.geoCfg(), a.geoReports(ctx)), service) {
		return errGeoWatch
	}
	if !a.enterWork() {
		return errRestoring
	}
	defer a.leaveWork()
	return st.SetGeoWatch(ctx, tgID, service, on)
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

// geoMarkWatched отмечает, за какими сервисами человек следит. Без проверки
// доступа и без чата следить нельзя — отметки нет.
func (a *App) geoMarkWatched(ctx context.Context, tgID int64, services []web.MiniGeoServiceDTO) {
	if !a.geoCanWatch(tgID) {
		return
	}
	watched := a.geoWatched(ctx, tgID)
	for i := range services {
		if s := &services[i]; s.Checks {
			on := slices.Contains(watched, s.ID)
			s.Watch = &on
		}
	}
}

// showGeoWatch — «Мои сервисы»: за чем следить.
func (a *App) showGeoWatch(ctx context.Context, chatID int64) {
	servers, _, err := a.geoUserServers(ctx, chatID)
	if err != nil || len(servers) == 0 || !a.geoShown(ctx) || !a.geoCanWatch(chatID) {
		a.showGeo(ctx, chatID, "", "")
		return
	}
	lang, cfg := a.lang(chatID), a.geoCfg()
	services := newGeoBoard(lang, cfg, a.geoReports(ctx), servers).serviceList()
	a.geoMarkWatched(ctx, chatID, services)
	var buttons []models.InlineKeyboardButton
	for _, s := range services {
		if data := cbGeo + ":wt:" + s.ID; s.Watch != nil && len(data) <= cbMaxLen {
			buttons = append(buttons, btn(geoMark(*s.Watch)+s.Title, data))
		}
	}
	a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "geo.watch_list", cfg.Days),
		append(geoPairs(buttons), navBack(lang, cbGeo+":m:"+model.GeoModeServices)))
}

// watchText — что изменилось на серверах человека у сервисов watched; "" —
// ничего.
func (b geoBoard) watchText(watched []string, changed geoChanges) string {
	var parts []string
	for _, id := range b.order {
		if !slices.Contains(watched, id) {
			continue
		}
		names, limits := map[string][]string{}, ""
		for i, s := range b.servers {
			c := b.cell(i, id)
			// С учётом настроек показа состояние могло и не измениться.
			if changed[s.exit][id] != c.state {
				continue
			}
			names[c.state] = append(names[c.state], s.names...)
			if c.state == model.GeoStatePartial {
				limits, _ = b.word(c)
			}
		}
		list := func(state string) string { return html.EscapeString(geoTitle(names[state], geoWatchNames)) }
		title := html.EscapeString(b.name(id))
		var lines []string
		if len(names[model.GeoStateYes]) > 0 {
			lines = append(lines, i18n.T(b.lang, "geo.w_back", title, list(model.GeoStateYes)))
		}
		if len(names[model.GeoStatePartial]) > 0 {
			lines = append(lines, i18n.T(b.lang, "geo.w_partial", title, list(model.GeoStatePartial), html.EscapeString(limits)))
		}
		if len(names[model.GeoStateNo]) > 0 {
			lines = append(lines, i18n.T(b.lang, "geo.w_lost", title, list(model.GeoStateNo)))
		}
		if len(lines) == 0 {
			continue
		}
		if len(names[model.GeoStateNo])+len(names[model.GeoStatePartial]) > 0 {
			if advice := b.advice(b.service(id)); advice != "" {
				lines = append(lines, advice)
			}
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	if len(parts) == 0 {
		return ""
	}
	return i18n.T(b.lang, "geo.w_title") + "\n\n" + strings.Join(parts, "\n\n")
}

// geoNotifyWatchers пишет тем, у кого изменились отмеченные сервисы: одно
// сообщение на человека за проход.
func (a *App) geoNotifyWatchers(ctx context.Context, changed geoChanges) {
	cfg := a.geoCfg()
	st, ok := a.geoStore()
	if !ok || len(changed) == 0 || !cfg.Enabled || cfg.View.HideWatch {
		return
	}
	watchers, err := st.GeoWatchers(ctx)
	if err != nil {
		a.log.Warn("геочек: кому сообщить", "err", err)
		return
	}
	touched := map[string]bool{}
	for _, services := range changed {
		for id := range services {
			touched[id] = true
		}
	}
	for tgID, watched := range watchers {
		if !slices.ContainsFunc(watched, func(id string) bool { return touched[id] }) {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(geoWatchPause):
		}
		if a.paused() {
			return
		}
		a.geoNotifyWatcher(ctx, cfg, tgID, watched, changed)
	}
}

func (a *App) geoNotifyWatcher(ctx context.Context, cfg model.GeoCheckConfig, tgID int64, watched []string, changed geoChanges) {
	u, err := a.storeRef().GetUser(ctx, tgID)
	if err != nil || u == nil || u.Blocked {
		return
	}
	servers, _, err := a.geoUserServers(ctx, tgID)
	if err != nil {
		a.log.Warn("геочек: серверы для уведомления", "err", err, "user", tgID)
		return
	}
	lang := a.lang(tgID)
	if text := newGeoBoard(lang, cfg, a.geoReports(ctx), servers).watchText(watched, changed); text != "" {
		a.notifyKB(ctx, tgID, text, [][]models.InlineKeyboardButton{{btn(i18n.T(lang, "btn.geocheck"), cbGeo+":list")}, {btn(i18n.T(lang, "geo.btn_watch"), cbGeo+":wl")}})
	}
}
