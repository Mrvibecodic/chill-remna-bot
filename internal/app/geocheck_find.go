package app

import (
	"context"
	"hash/fnv"
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

// Экраны конструктора «сервер — источник — страна». Ответ для чата, страниц и
// предпросмотра админки складывает одна geoBoard.find.

const (
	// geoFindFree — сколько строк показывать, пока человек ничего не выбрал.
	geoFindFree = 40
	// geoFindRows — предел строк ответа на странице.
	geoFindRows = 300
	// geoFindButtons — предел кнопок в списке выбора: у Telegram их 100.
	geoFindButtons = 90
)

// geoKey — короткий код значения для кнопок: названия и uuid туда не влезают.
func geoKey(v string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(v))
	return strconv.FormatUint(uint64(h.Sum32()), 36)
}

func geoScreenTitle(lang string, s model.GeoScreen) string {
	if s.Name != "" {
		return s.Name
	}
	switch s.ID {
	case model.GeoScreenFind:
		return i18n.T(lang, "geo.scr_find")
	case model.GeoScreenWorks:
		return i18n.T(lang, "geo.scr_works")
	case model.GeoScreenCountry:
		return i18n.T(lang, "geo.scr_country")
	case model.GeoScreenBases:
		return i18n.T(lang, "geo.scr_bases")
	}
	return s.ID
}

func geoScreenTab(lang string, s model.GeoScreen) web.MiniGeoTabDTO {
	icon, name := splitIcon(geoScreenTitle(lang, s))
	return web.MiniGeoTabDTO{ID: s.ID, Icon: icon, Name: name}
}

// geoScreenAsks — экран спрашивает этот источник.
func geoScreenAsks(s model.GeoScreen, src geoSource) bool {
	if s.Show == model.GeoShowAccess && !src.checks {
		return false
	}
	if len(s.Sources) > 0 {
		return slices.Contains(s.Sources, src.id)
	}
	return !src.hidden && (s.Kind == "" || (s.Kind == model.GeoKindBase) == src.base)
}

// geoFact — ответ одного источника об одном сервере. State и note — итог по всем
// выходам сервера, а страна у каждого выхода своя.
type geoFact struct {
	server               string
	source               geoSource
	country, state, note string
}

// key — значение измерения dim у ответа.
func (f geoFact) key(dim string) string {
	switch dim {
	case model.GeoDimServer:
		return geoKey(f.server)
	case model.GeoDimSource:
		return geoKey(f.source.id)
	}
	return f.country
}

// facts — всё, что экран может показать на серверах человека.
func (b geoBoard) facts(s model.GeoScreen) []geoFact {
	var out []geoFact
	seen := map[geoFact]bool{}
	for _, src := range b.sources {
		if !geoScreenAsks(s, src) {
			continue
		}
		access := map[string]geoNamed{}
		if src.checks {
			for _, n := range b.service(src.id) {
				access[n.name] = n
			}
		}
		for i, server := range b.servers {
			c, ok := b.cells[i][src.id]
			if !ok || (len(s.Countries) > 0 && !slices.Contains(s.Countries, c.country)) {
				continue
			}
			for _, h := range server.hosts {
				n := access[h.name]
				f := geoFact{server: h.name, source: src, country: c.country, state: n.state, note: n.note}
				if (len(s.Servers) == 0 || slices.Contains(s.Servers, h.id)) && !seen[f] && b.fits(s, f) {
					seen[f] = true
					out = append(out, f)
				}
			}
		}
	}
	return out
}

// fits — ответ проходит по доступу, и в нём есть что показать.
func (b geoBoard) fits(s model.GeoScreen, f geoFact) bool {
	works := f.state == model.GeoStateYes || (f.state == model.GeoStatePartial && s.Access == model.GeoAccessWorks)
	if s.Access != "" && !works {
		return false
	}
	if s.Show == model.GeoShowCountry {
		return f.country != ""
	}
	return b.shows(f.state) && (f.state != "" || f.country != "")
}

// find — экран конструктора: из чего выбирать и ответ на выбор sel. Выбор, для
// которого ответов больше нет, снимается.
func (b geoBoard) find(s model.GeoScreen, sel web.MiniGeoSel) web.MiniGeoFindDTO {
	dto := web.MiniGeoFindDTO{MiniGeoTabDTO: geoScreenTab(b.lang, s), Picks: []web.MiniGeoPickDTO{}, Groups: []web.MiniGeoGroupDTO{}}
	facts := b.facts(s)
	if len(facts) == 0 {
		dto.Note = i18n.T(b.lang, "geo.svc_empty")
		return dto
	}
	want := map[string]string{model.GeoDimServer: sel.Server, model.GeoDimSource: sel.Source, model.GeoDimCountry: sel.Country}
	for _, dim := range model.GeoDims {
		if want[dim] == "" || !slices.Contains(s.Pick, dim) || !slices.ContainsFunc(facts, func(f geoFact) bool { return f.key(dim) == want[dim] }) {
			delete(want, dim)
		}
	}
	chosen := func(f geoFact, except string) bool {
		for dim, key := range want {
			if dim != except && f.key(dim) != key {
				return false
			}
		}
		return true
	}
	bases := !slices.ContainsFunc(facts, func(f geoFact) bool { return !f.source.base })
	for _, dim := range s.Pick {
		word := dim
		if dim == model.GeoDimSource && bases {
			word = model.GeoKindBase
		}
		pick := web.MiniGeoPickDTO{Dim: dim, Title: i18n.T(b.lang, "geo.pick_"+word), Any: i18n.T(b.lang, "geo.any_"+word), Value: want[dim], Options: []web.MiniGeoOptionDTO{}}
		for _, f := range facts {
			key := f.key(dim)
			if key == "" || (key != want[dim] && !chosen(f, dim)) || slices.ContainsFunc(pick.Options, func(o web.MiniGeoOptionDTO) bool { return o.Key == key }) {
				continue
			}
			pick.Options = append(pick.Options, web.MiniGeoOptionDTO{Key: key, Name: b.factName(f, dim)})
		}
		// Выбирать из одного варианта нечего.
		if len(pick.Options) > 1 || pick.Value != "" {
			dto.Picks = append(dto.Picks, pick)
		}
	}
	found := slices.DeleteFunc(facts, func(f geoFact) bool { return !chosen(f, "") })
	switch {
	case len(found) == 0:
		dto.Note = i18n.T(b.lang, "geo.svc_empty")
	case len(found) > geoFindFree && len(want) == 0 && len(dto.Picks) > 0:
		dto.Note = i18n.T(b.lang, "geo.find_pick")
	default:
		b.fillFound(&dto, s, found)
	}
	return dto
}

func (b geoBoard) factName(f geoFact, dim string) string {
	switch dim {
	case model.GeoDimServer:
		return f.server
	case model.GeoDimSource:
		return f.source.title
	}
	if f.country == "" {
		return i18n.T(b.lang, "geo.find_nowhere")
	}
	return geoCountryLabel(b.lang, f.country)
}

// fillFound раскладывает найденное по группам. В строке — то, чего нет в
// заголовке группы и что в ответе не одно и то же.
func (b geoBoard) fillFound(dto *web.MiniGeoFindDTO, s model.GeoScreen, found []geoFact) {
	src := found[0].source
	oneSource := !slices.ContainsFunc(found, func(f geoFact) bool { return f.source != src })
	named := model.GeoDimServer
	if s.Group == model.GeoDimServer {
		named = model.GeoDimSource
	}
	at := map[string]int{}
	shown := map[string]bool{}
	for _, f := range found {
		shown[f.server] = true
		key := f.key(s.Group)
		i, ok := at[key]
		if !ok {
			i = len(dto.Groups)
			at[key] = i
			group := web.MiniGeoGroupDTO{Title: "<b>" + html.EscapeString(b.factName(f, s.Group)) + "</b>"}
			if s.Group == model.GeoDimCountry {
				group.Country = geoCountry(b.lang, f.country)
			}
			dto.Groups = append(dto.Groups, group)
		}
		row := web.MiniGeoRowDTO{Name: b.factName(f, named)}
		if s.Group == model.GeoDimCountry && !oneSource {
			row.Name += " — " + f.source.title
		}
		if s.Show != model.GeoShowAccess && s.Group != model.GeoDimCountry {
			row.Country = geoCountry(b.lang, f.country)
		}
		if s.Show != model.GeoShowCountry {
			_, row.Tone = geoStateWord(b.lang, f.state)
			row.Text = f.note
		}
		// Страна выхода в строке не названа — у сервера с двумя выходами она
		// была бы второй такой же.
		if !slices.Contains(dto.Groups[i].Rows, row) {
			dto.Groups[i].Rows = append(dto.Groups[i].Rows, row)
		}
	}
	for _, g := range dto.Groups {
		slices.SortStableFunc(g.Rows, func(x, y web.MiniGeoRowDTO) int { return geoToneRank(x.Tone) - geoToneRank(y.Tone) })
	}
	oldest := geoOldest(slices.DeleteFunc(slices.Clone(b.servers), func(s geoServer) bool {
		return !slices.ContainsFunc(s.hosts, func(h geoHost) bool { return shown[h.name] })
	}))
	dto.Checked, dto.Stale = i18n.T(b.lang, "geo.web_checked", geoDate(oldest)), geoStale(b.lang, oldest)
	if !oneSource {
		return
	}
	dto.Source = src.id
	if src.checks && s.Show != model.GeoShowCountry {
		all := b.service(src.id)
		list := slices.DeleteFunc(slices.Clone(all), func(n geoNamed) bool { return !shown[n.name] })
		dto.Advice = b.advice(list, len(list) == len(all))
	}
}

// geoToneRank — где работает, то выше.
func geoToneRank(tone string) int {
	return slices.Index([]string{web.GeoToneOK, web.GeoToneWarn, "", web.GeoToneBad}, tone)
}

// geoFindText — ответ экрана сообщением бота.
func geoFindText(lang string, dto web.MiniGeoFindDTO) string {
	text := i18n.T(lang, "geo.find", html.EscapeString(strings.TrimSpace(dto.Icon+" "+dto.Name)))
	for _, part := range []string{dto.Checked, dto.Stale} {
		text = geoJoin(text, "\n", part)
	}
	text = geoGroupsText(lang, geoJoin(text, "\n\n", dto.Advice), dto.Groups, func(r web.MiniGeoRowDTO) string {
		country := geoFlag(r.Country)
		if country != "" {
			country = "— " + country + " " + html.EscapeString(r.Country.Name)
		}
		return geoNamedRow(lang, r, country)
	})
	return geoJoin(text, "\n\n", dto.Note)
}

// geoSelData — действие кнопки с выбором человека: «geo:f:экран:сервер:источник:страна».
func geoSelData(action string, sel web.MiniGeoSel) string {
	return strings.Join([]string{cbGeo, action, sel.Screen, sel.Server, sel.Source, sel.Country}, ":")
}

func geoSelParse(val string) web.MiniGeoSel {
	p := append(strings.Split(val, ":"), "", "", "")
	return web.MiniGeoSel{Screen: p[0], Server: p[1], Source: p[2], Country: p[3]}
}

func geoSelWith(sel web.MiniGeoSel, dim, key string) web.MiniGeoSel {
	switch dim {
	case model.GeoDimServer:
		sel.Server = key
	case model.GeoDimSource:
		sel.Source = key
	case model.GeoDimCountry:
		sel.Country = key
	}
	return sel
}

// onGeoFind — кнопки экрана конструктора: f — ответ, p<измерение> — из чего
// выбирать, fw — следить за найденным источником.
func (a *App) onGeoFind(ctx context.Context, chatID int64, action string, sel web.MiniGeoSel) {
	screen, on := a.geoCfg().ShownScreen(sel.Screen)
	if !on {
		a.showGeo(ctx, chatID, "", "")
		return
	}
	empty := sel == (web.MiniGeoSel{Screen: sel.Screen})
	if action == "f" && empty {
		a.showGeo(ctx, chatID, sel.Screen, "")
		return
	}
	servers, ok := a.geoEnter(ctx, chatID)
	if !ok {
		return
	}
	lang := a.lang(chatID)
	dto := newGeoWideBoard(lang, a.geoCfg(), a.geoReports(ctx), servers).find(screen, sel)
	if action == "fw" && dto.Source != "" {
		a.flipGeoWatch(ctx, chatID, dto.Source)
		if empty {
			a.showGeo(ctx, chatID, sel.Screen, "")
			return
		}
	}
	for _, p := range dto.Picks {
		if action != "p"+p.Dim {
			continue
		}
		buttons := []models.InlineKeyboardButton{btn(geoMark(p.Value == "")+p.Any, geoSelData("f", geoSelWith(sel, p.Dim, "")))}
		for _, o := range p.Options[:min(len(p.Options), geoFindButtons)] {
			buttons = append(buttons, btn(geoMark(o.Key == p.Value)+truncRunes(o.Name, model.GeoNameMax), geoSelData("f", geoSelWith(sel, p.Dim, o.Key))))
		}
		text := i18n.T(lang, "geo.find_choose", html.EscapeString(p.Title))
		if rest := len(p.Options) - geoFindButtons; rest > 0 {
			text += "\n\n" + i18n.T(lang, "geo.svc_more", rest) + ". " + i18n.T(lang, "geo.find_pick")
		}
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, text,
			append(geoPairs(buttons), navBack(lang, geoSelData("f", sel))))
		return
	}
	a.sendGeoFind(ctx, chatID, dto, [][]models.InlineKeyboardButton{navBack(lang, cbGeo+":m:"+sel.Screen)})
}

// showGeoFind — экран конструктора, пока ничего не выбрано.
func (a *App) showGeoFind(ctx context.Context, chatID int64, servers []geoServer, id string, foot [][]models.InlineKeyboardButton) {
	screen, _ := a.geoCfg().View.Screen(id)
	a.sendGeoFind(ctx, chatID, newGeoWideBoard(a.lang(chatID), a.geoCfg(), a.geoReports(ctx), servers).find(screen, web.MiniGeoSel{}), foot)
}

func (a *App) sendGeoFind(ctx context.Context, chatID int64, dto web.MiniGeoFindDTO, foot [][]models.InlineKeyboardButton) {
	lang, sel := a.lang(chatID), web.MiniGeoSel{Screen: dto.ID}
	for _, p := range dto.Picks {
		sel = geoSelWith(sel, p.Dim, p.Value)
	}
	var rows [][]models.InlineKeyboardButton
	for _, p := range dto.Picks {
		value := p.Any
		if i := slices.IndexFunc(p.Options, func(o web.MiniGeoOptionDTO) bool { return o.Key == p.Value }); i >= 0 {
			value = p.Options[i].Name
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geo.btn_pick", p.Title, truncRunes(value, 32)), geoSelData("p"+p.Dim, sel))})
	}
	if dto.Source != "" {
		if watch := a.geoWatchButton(ctx, chatID, dto.Source, geoSelData("fw", sel)); watch != nil {
			rows = append(rows, watch)
		}
	}
	a.sendKBSection(ctx, chatID, assets.SectionMySubscription, geoFindText(lang, dto), append(rows, foot...))
}

// MiniGeoFind — экран конструктора для мини-аппа и кабинета.
func (a *App) MiniGeoFind(ctx context.Context, tgID int64, sel web.MiniGeoSel) web.MiniGeoFindDTO {
	lang, cfg := a.geoWebLang(tgID), a.geoCfg()
	screen, ok := cfg.ShownScreen(sel.Screen)
	if !ok || !a.geoShown(ctx) {
		return web.MiniGeoFindDTO{Picks: []web.MiniGeoPickDTO{}, Groups: []web.MiniGeoGroupDTO{}, Note: i18n.T(lang, "geo.svc_empty")}
	}
	servers, _, err := a.geoUserServers(ctx, tgID)
	dto := geoFindPage(newGeoWideBoard(lang, cfg, a.geoReports(ctx), servers), screen, sel)
	if err != nil {
		a.log.Warn("геочек: страница конструктора", "err", err, "user", tgID)
		dto.Note = geoPlain(i18n.T(lang, "subs.unavailable"))
	}
	return dto
}

// AdminWebGeoFind — экран с несохранёнными настройками на всех серверах панели.
func (a *App) AdminWebGeoFind(ctx context.Context, screen model.GeoScreen, sel web.MiniGeoSel) (web.MiniGeoFindDTO, error) {
	servers, err := a.geoAllServers(ctx)
	if err != nil {
		return web.MiniGeoFindDTO{}, err
	}
	return geoFindPage(newGeoWideBoard(a.botLang(), a.geoCfg(), a.geoReports(ctx), servers), screen, sel), nil
}

func geoFindPage(b geoBoard, screen model.GeoScreen, sel web.MiniGeoSel) web.MiniGeoFindDTO {
	dto := b.find(screen, sel)
	dto.Checked, dto.Stale, dto.Advice, dto.Note = geoPlain(dto.Checked), geoPlain(dto.Stale), geoPlain(dto.Advice), geoPlain(dto.Note)
	left, rest := geoFindRows, 0
	for i := range dto.Groups {
		g := &dto.Groups[i]
		n := min(len(g.Rows), left)
		g.Title, left, rest = geoPlain(g.Title), left-n, rest+len(g.Rows)-n
		g.Rows = g.Rows[:n]
	}
	if rest > 0 {
		dto.Groups = slices.DeleteFunc(dto.Groups, func(g web.MiniGeoGroupDTO) bool { return len(g.Rows) == 0 })
		dto.Note = geoPlain(i18n.T(b.lang, "geo.svc_more", rest))
	}
	return dto
}
