package app

import (
	"context"
	"html"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

// Вид «по сервисам»: сервис → страны, которые он видит → серверы. Сервис
// складывается из строк блоков «ИИ», «Доступность» и «Страна у сервисов»:
// страна Spotify лежит в одной, а пускает ли он — в другой.

// geoServiceOf — строки, чей сервис по коду не узнать. Остальные относятся к
// сервису с тем же кодом без «_access».
var geoServiceOf = map[string]string{
	"chatgpt_web": "chatgpt", "chatgpt_app": "chatgpt",
	"google_captcha": "google", "spotify_signup": "spotify", "reddit_guest": "reddit",
}

func geoServiceID(item string) string {
	if id, ok := geoServiceOf[item]; ok {
		return id
	}
	return strings.TrimSuffix(item, "_access")
}

// geoServiceState — что строка говорит о сервисе. Reddit закрыт только для
// гостя: после входа он работает.
func geoServiceState(it model.GeoItem) string {
	if it.ID == "reddit_guest" && it.State == model.GeoStateNo {
		return model.GeoStatePartial
	}
	return it.State
}

// geoSvcCell — сервис на одном выходе. state пуст — известна только страна.
type geoSvcCell struct {
	state, country string
}

func geoCells(cfg model.GeoCheckConfig, r model.GeoReport) map[string]geoSvcCell {
	states, countries, regions := map[string][]string{}, map[string]string{}, map[string]string{}
	for _, block := range []string{model.GeoBlockAI, model.GeoBlockAccess, model.GeoBlockServices} {
		if !cfg.BlockOn(block) {
			continue
		}
		for _, it := range r.Blocks[block] {
			if !cfg.ItemOn(block, it.ID) {
				continue
			}
			id := geoServiceID(it.ID)
			if block == model.GeoBlockServices {
				countries[id] = it.Country
				continue
			}
			states[id] = append(states[id], geoServiceState(it))
			if regions[id] == "" {
				regions[id] = it.Country
			}
		}
	}
	out := map[string]geoSvcCell{}
	for id, country := range countries {
		out[id] = geoSvcCell{country: country}
	}
	for id, list := range states {
		c := geoSvcCell{state: geoMergeState(list), country: countries[id]}
		if c.country == "" {
			c.country = regions[id]
		}
		out[id] = c
	}
	return out
}

// geoMergeState — общий итог проверок сервиса: непроверенное не считается, а
// расхождение — это «с ограничениями».
func geoMergeState(states []string) string {
	out := model.GeoStateUnknown
	for _, s := range states {
		switch {
		case s == model.GeoStateUnknown || s == out:
		case out == model.GeoStateUnknown:
			out = s
		default:
			return model.GeoStatePartial
		}
	}
	return out
}

// geoServiceCatalog — сервисы со стандартными названиями в порядке, который
// задал админ: известные и встреченные в отчётах.
func geoServiceCatalog(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport) []model.AdminGeoItem {
	catalog := geoCatalog(lang, reports)
	names := map[string]string{}
	var ids []string
	for _, block := range []string{model.GeoBlockAI, model.GeoBlockAccess, model.GeoBlockServices} {
		for _, it := range catalog[slices.Index(model.GeoBlocks, block)].Items {
			id := geoServiceID(it.ID)
			if names[id] == "" {
				ids = append(ids, id)
			}
			// Строка со страной называется именем самого сервиса.
			if names[id] == "" || block == model.GeoBlockServices {
				names[id] = it.Name
			}
		}
	}
	rank := map[string]int{}
	for i, s := range cfg.View.Services {
		rank[s.ID] = i - len(cfg.View.Services)
	}
	slices.SortStableFunc(ids, func(x, y string) int { return rank[x] - rank[y] })
	out := make([]model.AdminGeoItem, 0, len(ids))
	for _, id := range ids {
		out = append(out, model.AdminGeoItem{ID: id, Name: names[id]})
	}
	return out
}

func geoServiceView(cfg model.GeoCheckConfig, id string) model.GeoServiceView {
	for _, s := range cfg.View.Services {
		if s.ID == id {
			return s
		}
	}
	return model.GeoServiceView{ID: id}
}

// geoServices — сервисы по серверам человека. Сервис, о котором ни на одном
// сервере ничего не известно, пропускается.
func geoServices(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport, servers []geoServer) []web.MiniGeoServiceDTO {
	cells := make([]map[string]geoSvcCell, len(servers))
	for i, s := range servers {
		cells[i] = geoCells(cfg, s.report)
	}
	var out []web.MiniGeoServiceDTO
	for _, svc := range geoServiceCatalog(lang, cfg, reports) {
		view := geoServiceView(cfg, svc.ID)
		if view.Hidden {
			continue
		}
		dto := web.MiniGeoServiceDTO{ID: svc.ID, Title: svc.Name}
		if view.Name != "" {
			dto.Title = view.Name
		}
		dto.Icon, dto.Name = splitIcon(dto.Title)
		if geoFillService(lang, cfg, &dto, servers, cells) {
			out = append(out, dto)
		}
	}
	return out
}

// geoFillService раскладывает серверы по группам: страны (сначала те, где
// серверов больше), «доступно» без страны, «недоступно», «не проверено».
func geoFillService(lang string, cfg model.GeoCheckConfig, dto *web.MiniGeoServiceDTO, servers []geoServer, cells []map[string]geoSvcCell) bool {
	var (
		countries     []web.MiniGeoGroupDTO
		open          = web.MiniGeoGroupDTO{Title: i18n.T(lang, "geo.svc_yes"), Tone: web.GeoToneOK}
		closed        = web.MiniGeoGroupDTO{Title: i18n.T(lang, "geo.svc_no"), Tone: web.GeoToneBad}
		unknown       = web.MiniGeoGroupDTO{Title: i18n.T(lang, "geo.svc_unknown")}
		known, checks bool
		works, all    = map[string]bool{}, map[string]bool{}
		oldest        string
	)
	for i, s := range servers {
		c, found := cells[i][dto.ID]
		if !found {
			c.state = model.GeoStateUnknown
		}
		if oldest == "" || s.report.CheckedAt < oldest {
			oldest = s.report.CheckedAt
		}
		known = known || c.state != model.GeoStateUnknown || c.country != ""
		checks = checks || (found && c.state != "")
		country := geoCountry(lang, c.country)
		group := &open
		switch {
		case c.state == model.GeoStateNo:
			group = &closed
		case c.state == model.GeoStateUnknown:
			group = &unknown
		case country != nil && cfg.View.Group == model.GeoGroupCountry:
			at := slices.IndexFunc(countries, func(g web.MiniGeoGroupDTO) bool { return g.Country.Code == country.Code })
			if at < 0 {
				at = len(countries)
				countries = append(countries, web.MiniGeoGroupDTO{Country: country})
			}
			group = &countries[at]
		}
		for _, name := range s.names {
			all[name] = true
			if c.state != model.GeoStateNo && c.state != model.GeoStateUnknown {
				works[name] = true
			}
			row := web.MiniGeoRowDTO{Name: name}
			row.Text, row.Tone = geoStateWord(lang, c.state)
			if group.Country == nil {
				row.Country = country
			}
			if !slices.ContainsFunc(group.Rows, func(r web.MiniGeoRowDTO) bool { return r.Name == name }) {
				group.Rows = append(group.Rows, row)
			}
		}
	}
	if !known {
		return false
	}
	slices.SortStableFunc(countries, func(x, y web.MiniGeoGroupDTO) int { return len(y.Rows) - len(x.Rows) })
	dto.Checks, dto.Works, dto.Total = checks, len(works), len(all)
	dto.Checked = geoDate(oldest)
	groups := append(countries, open)
	if !cfg.View.HideNo {
		groups = append(groups, closed)
	}
	if !cfg.View.HideUnknown {
		groups = append(groups, unknown)
	}
	dto.Groups = slices.DeleteFunc(groups, func(g web.MiniGeoGroupDTO) bool { return len(g.Rows) == 0 })
	return true
}

// splitIcon отделяет эмодзи в начале подписи: на страницах он стоит на месте
// значка.
func splitIcon(label string) (icon, text string) {
	head, rest, ok := strings.Cut(strings.TrimSpace(label), " ")
	if !ok || strings.TrimSpace(rest) == "" || strings.ContainsFunc(head, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r < 0x80 }) {
		return "", strings.TrimSpace(label)
	}
	return head, strings.TrimSpace(rest)
}

// geoTidy убирает пробелы, оставшиеся от пустых переменных строки.
func geoTidy(line string) string {
	return strings.Join(strings.FieldsFunc(line, func(r rune) bool { return r == ' ' }), " ")
}

func geoFlag(c *web.MiniCountryDTO) string {
	if c == nil {
		return ""
	}
	return c.Flag
}

// geoIcon — значок состояния строки.
func geoIcon(lang, tone string) string {
	switch tone {
	case web.GeoToneOK:
		return i18n.T(lang, "geo.i_yes")
	case web.GeoToneWarn:
		return i18n.T(lang, "geo.i_partial")
	case web.GeoToneBad:
		return i18n.T(lang, "geo.i_no")
	}
	return i18n.T(lang, "geo.i_unknown")
}

// geoServiceText — сервис сообщением бота. Серверов у подписки бывает сколько
// угодно, поэтому строки сверх предела сообщения заменяются их числом.
func geoServiceText(lang string, s web.MiniGeoServiceDTO) string {
	const limit = 3500
	visible := func(t string) int { return utf8.RuneCountInString(stripHTMLTags(t)) }
	text := i18n.T(lang, "geo.svc", html.EscapeString(s.Title), s.Checked)
	if len(s.Groups) == 0 {
		return text + "\n\n" + i18n.T(lang, "geo.svc_empty")
	}
	used := visible(text)
	left := 0
	for _, g := range s.Groups {
		head := g.Title
		if g.Country != nil {
			head = geoTidy(i18n.T(lang, "geo.svc_country", g.Country.Flag, html.EscapeString(g.Country.Name)))
		}
		for i, r := range g.Rows {
			line := geoTidy(geoServiceRow(lang, s, r))
			if i == 0 {
				line = "\n" + head + "\n" + line
			}
			if left > 0 || used+visible(line) > limit {
				left++
				continue
			}
			used += visible(line) + 1
			text += "\n" + line
		}
	}
	if left > 0 {
		text += "\n\n" + i18n.T(lang, "geo.svc_more", left)
	}
	return text
}

func geoServiceRow(lang string, s web.MiniGeoServiceDTO, r web.MiniGeoRowDTO) string {
	name, flag := html.EscapeString(r.Name), geoFlag(r.Country)
	switch {
	case r.Tone == "" && r.Text == "":
		return i18n.T(lang, "geo.svc_row", i18n.T(lang, "geo.i_country"), name, flag)
	case r.Tone == web.GeoToneWarn:
		return i18n.T(lang, "geo.svc_row_note", geoIcon(lang, r.Tone), name, flag, html.EscapeString(r.Text))
	}
	return i18n.T(lang, "geo.svc_row", geoIcon(lang, r.Tone), name, flag)
}

// geoServiceLabel — кнопка сервиса. Сколько серверов его пускают, известно,
// только если доступ проверялся.
func geoServiceLabel(lang string, s web.MiniGeoServiceDTO) string {
	if !s.Checks {
		return truncRunes(s.Title, model.GeoNameMax)
	}
	return i18n.T(lang, "geo.svc_btn", truncRunes(s.Title, model.GeoNameMax), s.Works, s.Total)
}

func geoModeTab(lang, mode string) string {
	if mode == model.GeoModeServices {
		return i18n.T(lang, "geo.tab_services")
	}
	return i18n.T(lang, "geo.tab_servers")
}

// showGeoServices — список сервисов или один из них (id).
func (a *App) showGeoServices(ctx context.Context, chatID int64, servers []geoServer, id string, foot [][]models.InlineKeyboardButton) {
	lang, cfg := a.lang(chatID), a.geoCfg()
	services := geoServices(lang, cfg, a.geoReports(ctx), servers)
	for _, s := range services {
		if s.ID == id {
			a.sendKBSection(ctx, chatID, assets.SectionMySubscription, geoServiceText(lang, s),
				[][]models.InlineKeyboardButton{navBack(lang, cbGeo+":m:"+model.GeoModeServices)})
			return
		}
	}
	if len(services) == 0 {
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "geo.none"), foot)
		return
	}
	var rows [][]models.InlineKeyboardButton
	for _, s := range services {
		data := cbGeo + ":s:" + s.ID
		if len(data) > cbMaxLen {
			continue
		}
		b := btn(geoServiceLabel(lang, s), data)
		if last := len(rows) - 1; last >= 0 && len(rows[last]) < cfg.View.Columns {
			rows[last] = append(rows[last], b)
			continue
		}
		rows = append(rows, []models.InlineKeyboardButton{b})
	}
	a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "geo.svc_list"), append(rows, foot...))
}

// geoButton — кнопка раздела в «Мои подписки». Премиум-эмодзи встаёт на место
// эмодзи из подписи.
func (a *App) geoButton(lang string) models.InlineKeyboardButton {
	view := a.geoCfg().View
	b := btn(i18n.T(lang, "btn.geocheck"), cbGeo+":list")
	b.Style = menuStyleValue(view.ButtonStyle)
	if view.ButtonIcon != "" && !a.iconsOff.Load() {
		_, b.Text = splitIcon(b.Text)
		b.IconCustomEmojiID = view.ButtonIcon
	}
	return b
}

// probeGeoIcon проверяет премиум-эмодзи кнопки отправкой администратору.
func (a *App) probeGeoIcon(ctx context.Context, chatID int64, icon string) bool {
	return validCustomEmojiID(icon) && a.probeMenuButtonIcon(ctx, chatID, model.MenuButton{Text: i18n.T(a.botLang(), "btn.geocheck")}, icon)
}

// geoWebButton — подпись раздела на страницах и её значок. Стандартную подпись
// страницы рисуют со своим значком.
func geoWebButton(lang string) (label, icon string) {
	icon, label = splitIcon(i18n.T(lang, "btn.geocheck"))
	if _, own := i18n.Effective(lang, "btn.geocheck"); !own {
		icon = ""
	}
	return label, icon
}

// geoWebTexts — слова страницы раздела.
func geoWebTexts(lang string) web.MiniGeoTextsDTO {
	return web.MiniGeoTextsDTO{
		Title: i18n.T(lang, "geo.web_title"), None: i18n.T(lang, "geo.web_none"), Empty: stripHTMLTags(i18n.T(lang, "geo.empty")),
		HintServers: i18n.T(lang, "geo.web_hint"), HintServices: i18n.T(lang, "geo.web_svc_hint"),
		PickServer: i18n.T(lang, "geo.web_pick_server"), PickService: i18n.T(lang, "geo.web_pick_service"),
		TabServers: i18n.T(lang, "geo.tab_servers"), TabServices: i18n.T(lang, "geo.tab_services"),
		ServiceEmpty: stripHTMLTags(i18n.T(lang, "geo.svc_empty")),
	}
}

// miniGeoDTO — страница раздела по готовому списку серверов.
func miniGeoDTO(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport, servers []geoServer) web.MiniGeoDTO {
	dto := web.MiniGeoDTO{Servers: []web.MiniGeoServerDTO{}, Services: []web.MiniGeoServiceDTO{}, Modes: cfg.ShownModes(), Texts: geoWebTexts(lang)}
	if slices.Contains(dto.Modes, model.GeoModeServers) {
		for _, s := range servers {
			dto.Servers = append(dto.Servers, web.MiniGeoServerDTO{ID: s.exit, Names: s.names, Checked: i18n.T(lang, "geo.web_checked", geoDate(s.report.CheckedAt)), Blocks: geoBlocks(lang, cfg, s.report)})
		}
	}
	if slices.Contains(dto.Modes, model.GeoModeServices) {
		for _, s := range geoServices(lang, cfg, reports, servers) {
			s.Checked = i18n.T(lang, "geo.web_checked", s.Checked)
			if s.Checks {
				s.Count = i18n.T(lang, "geo.web_count", s.Works, s.Total)
			}
			for i := range s.Groups {
				s.Groups[i].Title = html.UnescapeString(stripHTMLTags(s.Groups[i].Title))
			}
			dto.Services = append(dto.Services, s)
		}
	}
	return dto
}

// AdminWebGeoPreview — страница пользователя, у которого есть все серверы
// панели, с сохранёнными настройками.
func (a *App) AdminWebGeoPreview(ctx context.Context) (web.AdminGeoPreview, error) {
	topo, err := a.geoTopology(ctx, false)
	if topo == nil {
		return web.AdminGeoPreview{}, err
	}
	lang, cfg, reports := a.botLang(), a.geoCfg(), a.geoReports(ctx)
	squads := make([]string, 0, len(topo.squads))
	for _, s := range topo.squads {
		squads = append(squads, s.UUID)
	}
	out := web.AdminGeoPreview{Button: i18n.T(lang, "btn.geocheck"), Style: menuStyleValue(cfg.View.ButtonStyle)}
	out.Page = miniGeoDTO(lang, cfg, reports, geoServers(cfg, topo, reports, squads))
	return out, nil
}
