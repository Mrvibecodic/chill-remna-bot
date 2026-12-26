package app

import (
	"context"
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// «Вид для пользователя → 🧱 Экраны»: какие виды раздела включены, в каком
// порядке, и настройки экранов конструктора.

// geoListPage — сколько значений перечня на странице.
const geoListPage = 24

// geoScreenList — перечень значений экрана, который ограничивает измерение dim.
func geoScreenList(s *model.GeoScreen, dim string) *[]string {
	switch dim {
	case model.GeoDimServer:
		return &s.Servers
	case model.GeoDimSource:
		return &s.Sources
	}
	return &s.Countries
}

// geoScreenOptions — из чего складывается перечень dim. Отмеченное, но пропавшее
// из панели остаётся в конце, чтобы его можно было снять.
func (a *App) geoScreenOptions(ctx context.Context, lang string, s model.GeoScreen, dim string) []model.AdminGeoItem {
	var out []model.AdminGeoItem
	switch reports := a.geoReports(ctx); dim {
	case model.GeoDimServer:
		if topo, err := a.geoTopology(ctx, false); topo != nil {
			out = geoHostItems(topo)
		} else {
			a.log.Warn("геочек: серверы для экрана", "err", err)
		}
	case model.GeoDimSource:
		for _, src := range geoSources(lang, a.geoCfg(), reports) {
			out = append(out, model.AdminGeoItem{ID: src.id, Name: src.title})
		}
	case model.GeoDimCountry:
		out = geoSeenCountries(lang, reports)
	}
	for _, id := range *geoScreenList(&s, dim) {
		if !slices.ContainsFunc(out, func(it model.AdminGeoItem) bool { return it.ID == id }) {
			out = append(out, model.AdminGeoItem{ID: id, Name: "❔ " + id})
		}
	}
	return out
}

func (a *App) showGeoScreens(ctx context.Context, chatID int64) {
	lang, cfg := a.lang(chatID), a.geoCfg()
	modes := slices.Clone(cfg.View.Modes)
	for _, m := range cfg.View.ModeIDs() {
		if !slices.Contains(modes, m) {
			modes = append(modes, m)
		}
	}
	var rows [][]models.InlineKeyboardButton
	for _, m := range modes {
		rows = append(rows, []models.InlineKeyboardButton{btn(geoMark(slices.Contains(cfg.View.Modes, m))+geoModeTab(lang, cfg.View, m), "gadm:sc:"+m)})
	}
	if len(cfg.View.Screens) < model.GeoMaxScreens {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_screen_add"), "gadm:scnew")})
	}
	text := i18n.T(lang, "geoadm.screens_title")
	if len(cfg.ShownModes()) < len(cfg.View.Modes) {
		text += "\n\n" + i18n.T(lang, "geoadm.look_no_blocks")
	}
	a.sendIfaceKB(ctx, chatID, text, append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_screens_reset"), "gadm:scrst")},
		geoBack(lang, "gadm:look")))
}

func (a *App) showGeoScreen(ctx context.Context, chatID int64, id string) {
	lang, v := a.lang(chatID), a.geoCfg().View
	if !slices.Contains(v.ModeIDs(), id) {
		a.showGeoScreens(ctx, chatID)
		return
	}
	toggle := "geoadm.screen_off"
	at := slices.Index(v.Modes, id)
	if at >= 0 {
		toggle = "geoadm.screen_on"
	}
	rows := [][]models.InlineKeyboardButton{{btn(i18n.T(lang, toggle), "gadm:scf:"+id)}}
	var move []models.InlineKeyboardButton
	if at > 0 {
		move = append(move, btn(i18n.T(lang, "mbt.btn_up"), "gadm:scu:"+id))
	}
	if at >= 0 && at+1 < len(v.Modes) {
		move = append(move, btn(i18n.T(lang, "mbt.btn_down"), "gadm:scd:"+id))
	}
	if len(move) > 0 {
		rows = append(rows, move)
	}
	text := "geoadm.mode_" + id
	if s, ok := v.Screen(id); ok {
		text = "geoadm.screen_title"
		for _, dim := range model.GeoDims {
			rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_only_"+dim, geoScreenOnly(lang, s, dim)), "gadm:scl:"+id+":"+dim+":0")})
		}
		var picks []models.InlineKeyboardButton
		for _, dim := range model.GeoDims {
			picks = append(picks, btn(geoMark(slices.Contains(s.Pick, dim))+i18n.T(lang, "geo.pick_"+dim), "gadm:scp:"+id+":"+dim))
		}
		rows = append(append(rows,
			[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_show", i18n.T(lang, "geoadm.show_"+s.Show)), "gadm:scs:"+id)},
			[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_access", i18n.T(lang, "geoadm.access_"+s.Access)), "gadm:sca:"+id)},
			[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_screen_group", i18n.T(lang, "geoadm.by_"+s.Group)), "gadm:scg:"+id)},
			[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_picks"), "gadm:sc:"+id)}), geoPairs(picks)...)
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_name"), "gadm:scn:"+id), btn(i18n.T(lang, "geoadm.btn_screen_del"), "gadm:scx:"+id)})
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, text, html.EscapeString(geoModeTab(lang, v, id))), append(rows, geoBack(lang, "gadm:scr")))
}

// geoScreenOnly — чем ограничено измерение: сколько отмечено или что берётся само.
func geoScreenOnly(lang string, s model.GeoScreen, dim string) string {
	if n := len(*geoScreenList(&s, dim)); n > 0 {
		return strconv.Itoa(n)
	}
	if dim == model.GeoDimSource {
		return i18n.T(lang, "geoadm.kind_"+s.Kind)
	}
	return i18n.T(lang, "geoadm.only_all")
}

// showGeoScreenList — перечень dim экрана: отмеченное и есть ограничение.
func (a *App) showGeoScreenList(ctx context.Context, chatID int64, id, dim string, page int) {
	lang := a.lang(chatID)
	s, ok := a.geoCfg().View.Screen(id)
	if !ok || !slices.Contains(model.GeoDims, dim) {
		a.showGeoScreens(ctx, chatID)
		return
	}
	chosen, options := *geoScreenList(&s, dim), a.geoScreenOptions(ctx, lang, s, dim)
	pages := (len(options) + geoListPage - 1) / geoListPage
	page = max(0, min(page, pages-1))
	var buttons []models.InlineKeyboardButton
	for _, it := range options[min(len(options), page*geoListPage):min(len(options), (page+1)*geoListPage)] {
		buttons = append(buttons, btn(geoMark(slices.Contains(chosen, it.ID))+truncRunes(it.Name, model.GeoNameMax), "gadm:sct:"+id+":"+dim+":"+geoKey(it.ID)))
	}
	rows := geoPairs(buttons)
	if nav := paginationRow("gadm:scl:"+id+":"+dim+":", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
		rows = append(rows, nav)
	}
	switch {
	case len(chosen) > 0:
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_only_clear"), "gadm:scc:"+id+":"+dim)})
	case dim == model.GeoDimSource:
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_kind", i18n.T(lang, "geoadm.kind_"+s.Kind)), "gadm:sck:"+id)})
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.only_title", html.EscapeString(geoScreenTitle(lang, s)), i18n.T(lang, "geo.pick_"+dim)), append(rows, geoBack(lang, "gadm:sc:"+id)))
}

// geoNext — следующее значение по кругу.
func geoNext(list []string, v string) string {
	return list[(slices.Index(list, v)+1)%len(list)]
}

// geoNewID — свободный код для новой подборки или экрана.
func geoNewID(taken func(id string) bool) string {
	for n := 1; ; n++ {
		if id := "s" + strconv.Itoa(n); !taken(id) {
			return id
		}
	}
}

// editGeoView правит вид раздела и показывает следующий экран.
func (a *App) editGeoView(ctx context.Context, chatID int64, edit func(v *model.GeoView), show func()) {
	a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) {
		edit(&g.View)
		g.View.KeepModes()
	}, show)
}

func (a *App) editGeoScreen(ctx context.Context, chatID int64, id string, edit func(s *model.GeoScreen), show func()) {
	a.editGeoView(ctx, chatID, func(v *model.GeoView) {
		if i := slices.IndexFunc(v.Screens, func(s model.GeoScreen) bool { return s.ID == id }); i >= 0 {
			edit(&v.Screens[i])
		}
	}, show)
}

func (a *App) addGeoScreen(ctx context.Context, chatID int64, name string) {
	id := ""
	a.editGeoView(ctx, chatID, func(v *model.GeoView) {
		ids := v.ModeIDs()
		id = geoNewID(func(id string) bool { return slices.Contains(ids, id) })
		s := model.GeoDefaultScreens()[0]
		s.ID, s.Name = id, name
		v.Screens = append(v.Screens, s)
	}, func() { a.showGeoScreen(ctx, chatID, id) })
}

// onGeoScreens — действия раздела «Экраны».
func (a *App) onGeoScreens(ctx context.Context, chatID int64, action, arg string) {
	p := append(strings.Split(arg, ":"), "", "")
	id, dim, value := p[0], p[1], p[2]
	card := func() { a.showGeoScreen(ctx, chatID, id) }
	edit := func(change func(s *model.GeoScreen)) { a.editGeoScreen(ctx, chatID, id, change, card) }
	switch action {
	case "scr":
		a.showGeoScreens(ctx, chatID)
	case "sc":
		card()
	case "scf":
		a.editGeoView(ctx, chatID, func(v *model.GeoView) { v.Modes = geoFlip(v.Modes, id) }, card)
	case "scu", "scd":
		delta := 1
		if action == "scu" {
			delta = -1
		}
		a.editGeoView(ctx, chatID, func(v *model.GeoView) { geoSwap(v.Modes, slices.Index(v.Modes, id), delta) }, card)
	case "scs":
		edit(func(s *model.GeoScreen) {
			s.Show = geoNext([]string{model.GeoShowBoth, model.GeoShowAccess, model.GeoShowCountry}, s.Show)
		})
	case "sca":
		edit(func(s *model.GeoScreen) {
			s.Access = geoNext([]string{"", model.GeoAccessWorks, model.GeoAccessFull}, s.Access)
		})
	case "scg":
		edit(func(s *model.GeoScreen) { s.Group = geoNext(model.GeoDims, s.Group) })
	case "scp":
		if slices.Contains(model.GeoDims, dim) {
			edit(func(s *model.GeoScreen) { s.Pick = geoFlip(s.Pick, dim) })
		}
	case "sck":
		a.editGeoScreen(ctx, chatID, id, func(s *model.GeoScreen) {
			s.Kind = geoNext([]string{"", model.GeoKindService, model.GeoKindBase}, s.Kind)
		}, func() { a.showGeoScreenList(ctx, chatID, id, model.GeoDimSource, 0) })
	case "scl":
		page, _ := strconv.Atoi(value)
		a.showGeoScreenList(ctx, chatID, id, dim, page)
	case "sct":
		a.flipGeoScreenValue(ctx, chatID, id, dim, value)
	case "scc":
		a.editGeoScreen(ctx, chatID, id, func(s *model.GeoScreen) { *geoScreenList(s, dim) = []string{} }, func() { a.showGeoScreenList(ctx, chatID, id, dim, 0) })
	case "scn":
		a.askGeoName(ctx, chatID, "screen:"+id, "gadm:sc:"+id)
	case "scnew":
		a.askGeoName(ctx, chatID, "newscreen:", "gadm:scr")
	case "scx":
		a.editGeoView(ctx, chatID, func(v *model.GeoView) {
			v.Screens = slices.DeleteFunc(v.Screens, func(s model.GeoScreen) bool { return s.ID == id })
		}, func() { a.showGeoScreens(ctx, chatID) })
	case "scrst":
		a.editGeoView(ctx, chatID, func(v *model.GeoView) { v.Screens = model.GeoDefaultScreens() }, func() { a.showGeoScreens(ctx, chatID) })
	}
}

// flipGeoScreenValue отмечает значение перечня по его короткому коду key.
func (a *App) flipGeoScreenValue(ctx context.Context, chatID int64, id, dim, key string) {
	s, _ := a.geoCfg().View.Screen(id)
	options := a.geoScreenOptions(ctx, a.lang(chatID), s, dim)
	i := slices.IndexFunc(options, func(it model.AdminGeoItem) bool { return geoKey(it.ID) == key })
	if i < 0 {
		a.showGeoScreenList(ctx, chatID, id, dim, 0)
		return
	}
	a.editGeoScreen(ctx, chatID, id, func(s *model.GeoScreen) {
		list := geoScreenList(s, dim)
		*list = geoFlip(*list, options[i].ID)
	}, func() { a.showGeoScreenList(ctx, chatID, id, dim, i/geoListPage) })
}
