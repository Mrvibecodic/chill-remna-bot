package app

import (
	"context"
	"html"
	"slices"
	"strings"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

// Подсказки по отчётам: какой сервер включить, чем сервис ограничен, для чего
// сервер подходит, что работает на серверах тарифа.

const (
	// geoStaleDays — с какого возраста проверки предупреждать, что она давняя.
	geoStaleDays = 3
	// geoSetPrefix отличает подборку от сервиса там, где показ у них общий.
	geoSetPrefix = "set:"
	// geoPlanWorks — сколько сервисов называть у тарифа.
	geoPlanWorks = 8
)

var geoNow = time.Now

// geoStale — предупреждение о давней проверке; "" — проверка свежая.
func geoStale(lang, checkedAt string) string {
	at, err := time.Parse(time.RFC3339, checkedAt)
	if err != nil {
		return ""
	}
	days := int(geoNow().Sub(at).Hours() / 24)
	if days < geoStaleDays {
		return ""
	}
	return i18n.T(lang, "geo.stale", days)
}

// geoItemNote — ключ пояснения к строке «с ограничениями»; "" — причина
// неизвестна.
func geoItemNote(it model.GeoItem) string {
	if it.State != model.GeoStatePartial {
		return ""
	}
	switch it.ID {
	case "netflix_access":
		return "geo.n_netflix"
	case "google_captcha":
		return "geo.n_captcha"
	}
	return ""
}

// geoServiceNote — то же для сервиса, который складывается из проверок items.
func geoServiceNote(id string, items map[string]model.GeoItem) string {
	switch id {
	case "netflix":
		return geoItemNote(items["netflix_access"])
	case "google":
		return geoItemNote(items["google_captcha"])
	case "reddit":
		return "geo.n_login"
	case "chatgpt":
		site, app := items["chatgpt_web"].State, items["chatgpt_app"].State
		switch {
		case site == model.GeoStateYes && app == model.GeoStateNo:
			return "geo.n_site"
		case site == model.GeoStateNo && app == model.GeoStateYes:
			return "geo.n_app"
		}
	}
	return ""
}

// geoRisk — ступень риска адреса: 0 — низкий, 2 — высокий.
func geoRisk(r model.GeoReport) int {
	for _, it := range r.Blocks[model.GeoBlockReputation] {
		if it.ID == "risk" {
			return min(it.Percent/34, 2)
		}
	}
	return 1
}

// advice — какой сервер включить: где работает полностью, из таких — с меньшим
// риском адреса, дальше — порядок подписки. Не на связи — не советуем.
func (b geoBoard) advice(list []geoNamed) string {
	if b.cfg.View.HideAdvice || len(list) < 2 {
		return ""
	}
	online := func(state string) (out []geoNamed) {
		for _, x := range list {
			if x.state == state && !x.off {
				out = append(out, x)
			}
		}
		return out
	}
	safest := func(in []geoNamed) geoNamed {
		return slices.MinFunc(in, func(x, y geoNamed) int { return x.risk - y.risk })
	}
	full, partial := online(model.GeoStateYes), online(model.GeoStatePartial)
	switch {
	case len(full) == len(list):
		return i18n.T(b.lang, "geo.advice_any")
	case len(full) > 0:
		return i18n.T(b.lang, "geo.advice", html.EscapeString(safest(full).name))
	case len(partial) > 0:
		best := safest(partial)
		return i18n.T(b.lang, "geo.advice_partial", html.EscapeString(best.name), html.EscapeString(best.note))
	case slices.ContainsFunc(list, func(x geoNamed) bool { return x.state != model.GeoStateNo }):
		return ""
	}
	return i18n.T(b.lang, "geo.advice_none")
}

// geoSetTitle — название подборки: своё или стандартное.
func geoSetTitle(lang string, s model.GeoSet) string {
	if s.Name != "" {
		return s.Name
	}
	switch s.ID {
	case model.GeoSetAI:
		return i18n.T(lang, "geo.set_ai")
	case model.GeoSetVideo:
		return i18n.T(lang, "geo.set_video")
	case model.GeoSetMusic:
		return i18n.T(lang, "geo.set_music")
	}
	return s.ID
}

// setState — подборка на сервере i и чего в ней не хватает. Сервис без проверки
// доступа и выключенный в «Что показывать» не участвуют.
func (b geoBoard) setState(i int, set model.GeoSet) (state, note string) {
	by, total := map[string][]string{}, 0
	for _, id := range set.Services {
		if c := b.cells[i][id]; c.state != "" {
			by[c.state] = append(by[c.state], b.name(id))
			total++
		}
	}
	for _, state := range []string{model.GeoStateUnknown, model.GeoStateYes, model.GeoStateNo} {
		if len(by[state]) == total {
			note, _ = geoStateWord(b.lang, state)
			return state, note
		}
	}
	var parts []string
	for _, p := range [][2]string{{model.GeoStateNo, "geo.set_no"}, {model.GeoStatePartial, "geo.set_limited"}, {model.GeoStateUnknown, "geo.set_unknown"}} {
		if names := by[p[0]]; len(names) > 0 {
			parts = append(parts, i18n.T(b.lang, p[1], strings.Join(names, ", ")))
		}
	}
	return model.GeoStatePartial, strings.Join(parts, "; ")
}

// setList — подборки в том же виде, что и сервисы. Подборка, о которой ничего не
// известно, пропускается.
func (b geoBoard) setList() []web.MiniGeoServiceDTO {
	titles := [][2]string{{model.GeoStateYes, "geo.set_all"}, {model.GeoStatePartial, "geo.set_some"}, {model.GeoStateNo, "geo.svc_no"}, {model.GeoStateUnknown, "geo.svc_unknown"}}
	var out []web.MiniGeoServiceDTO
	for _, set := range b.cfg.View.Sets {
		list := b.byName(func(i int) (string, string) { return b.setState(i, set) })
		if !slices.ContainsFunc(list, func(n geoNamed) bool { return n.state != model.GeoStateUnknown }) {
			continue
		}
		dto := b.page(geoSetPrefix+set.ID, geoSetTitle(b.lang, set), list, model.GeoStateYes)
		dto.Checks, dto.Advice = true, b.advice(list)
		for _, t := range titles {
			group := web.MiniGeoGroupDTO{Title: i18n.T(b.lang, t[1])}
			_, group.Tone = geoStateWord(b.lang, t[0])
			for _, n := range list {
				if n.state == t[0] {
					group.Rows = append(group.Rows, web.MiniGeoRowDTO{Name: n.name, Text: n.note, Tone: group.Tone})
				}
			}
			if len(group.Rows) > 0 && b.shows(t[0]) {
				dto.Groups = append(dto.Groups, group)
			}
		}
		out = append(out, dto)
	}
	return out
}

// marks — метки серверов: эмодзи подборок, которые работают на них целиком.
// legend — что они значат; "" — меток нет.
func (b geoBoard) marks() (marks []string, legend string) {
	marks = make([]string, len(b.servers))
	var names []string
	for _, set := range b.cfg.View.Sets {
		title := geoSetTitle(b.lang, set)
		icon, _ := splitIcon(title)
		if icon == "" {
			continue
		}
		shown := false
		for i := range b.servers {
			if state, _ := b.setState(i, set); state == model.GeoStateYes {
				marks[i] += icon
				shown = true
			}
		}
		if shown {
			names = append(names, title)
		}
	}
	if len(names) == 0 {
		return marks, ""
	}
	return marks, i18n.T(b.lang, "geo.marks", html.EscapeString(strings.Join(names, ", ")))
}

// table — сервисы и серверы одной таблицей; nil — сравнивать нечего.
func (b geoBoard) table(services []web.MiniGeoServiceDTO) *web.MiniGeoTableDTO {
	if len(b.servers) < 2 || len(services) == 0 {
		return nil
	}
	t := &web.MiniGeoTableDTO{}
	for _, s := range b.servers {
		t.Servers = append(t.Servers, geoShortName(s.names))
	}
	for _, svc := range services {
		row := web.MiniGeoTableRowDTO{Icon: svc.Icon, Name: svc.Name}
		for i := range b.servers {
			c := b.cell(i, svc.ID)
			text, tone := b.word(c)
			cell := web.MiniGeoCellDTO{Text: text, Country: geoCountry(b.lang, c.country)}
			if c.state != "" {
				cell.Icon = geoIcon(b.lang, tone)
			}
			row.Cells = append(row.Cells, cell)
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

// geoPlanServices — что полностью работает на серверах тарифа в каждом из
// наборов сквадов terms. Берутся серверы на связи и отчёты не старше двух
// периодов проверки. Панель не спрашивается: сквады, хосты и ноды обновляет
// проход геочека, а витрина его не ждёт.
func (a *App) geoPlanServices(ctx context.Context, lang string, terms ...[]string) []string {
	cfg := a.geoCfg()
	a.geo.mu.Lock()
	topo := a.geo.topo
	a.geo.mu.Unlock()
	if len(terms) == 0 || cfg.View.HidePlans || i18n.T(lang, "geo.plan", "1") == "" || !a.geoShown(ctx) || topo == nil || topo.panel != a.panelClient() {
		return nil
	}
	fresh := map[string]model.GeoReport{}
	for id, r := range a.geoReports(ctx) {
		if at, err := time.Parse(time.RFC3339, r.CheckedAt); err == nil && geoNow().Sub(at) <= time.Duration(2*cfg.Days)*24*time.Hour {
			fresh[id] = r
		}
	}
	boards := make([]geoBoard, 0, len(terms))
	for _, squads := range terms {
		boards = append(boards, newGeoBoard(lang, cfg, fresh, geoServers(cfg, topo, fresh, squads)))
	}
	var out []string
	for _, id := range boards[0].order {
		missing := slices.ContainsFunc(boards, func(b geoBoard) bool {
			return !slices.ContainsFunc(b.service(id), func(n geoNamed) bool { return n.state == model.GeoStateYes && !n.off })
		})
		// Доступ к API покупателю тарифа ни о чём не говорит.
		if !missing && !strings.HasPrefix(id, "api_") {
			out = append(out, boards[0].name(id))
		}
	}
	return out[:min(len(out), geoPlanWorks)]
}

// geoPlanLine — та же строка для карточки тарифа в чате.
func (a *App) geoPlanLine(ctx context.Context, lang string, terms ...[]string) string {
	names := a.geoPlanServices(ctx, lang, terms...)
	if len(names) == 0 {
		return ""
	}
	return i18n.T(lang, "geo.plan", html.EscapeString(strings.Join(names, ", ")))
}

// geoCheckable — сервисы, чей доступ проверяется, в порядке показа.
func geoCheckable(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport) []string {
	on := map[string]bool{}
	for _, b := range geoCatalog(lang, reports) {
		if b.ID != model.GeoBlockAI && b.ID != model.GeoBlockAccess {
			continue
		}
		for _, it := range b.Items {
			on[geoServiceID(it.ID)] = on[geoServiceID(it.ID)] || cfg.ItemOn(b.ID, it.ID)
		}
	}
	out := []string{}
	for _, it := range geoServiceCatalog(lang, cfg, reports) {
		if on[it.ID] {
			out = append(out, it.ID)
		}
	}
	return out
}
