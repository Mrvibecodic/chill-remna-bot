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

// geoSourceID — источник, к которому относится строка отчёта: сервис или сама
// строка, если это геобаза.
func geoSourceID(block, item string) string {
	if block == model.GeoBlockCountry || block == model.GeoBlockGeoIP {
		return model.GeoItemKey(block, item)
	}
	return geoServiceID(item)
}

// geoServiceState — что строка говорит о сервисе. Reddit закрыт только для
// гостя: после входа он работает.
func geoServiceState(it model.GeoItem) string {
	if it.ID == "reddit_guest" && it.State == model.GeoStateNo {
		return model.GeoStatePartial
	}
	return it.State
}

// geoSvcCell — сервис или геобаза на одном выходе. state пуст — известна только страна.
type geoSvcCell struct {
	state, country string
	// note — ключ текста: чем именно сервис ограничен.
	note string
}

func geoCells(cfg model.GeoCheckConfig, r model.GeoReport) map[string]geoSvcCell {
	states, countries, regions := map[string][]string{}, map[string]string{}, map[string]string{}
	items := map[string]model.GeoItem{}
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
			items[it.ID] = it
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
	for _, block := range []string{model.GeoBlockCountry, model.GeoBlockGeoIP} {
		for _, it := range r.Blocks[block] {
			if cfg.BlockOn(block) && cfg.ItemOn(block, it.ID) {
				out[model.GeoItemKey(block, it.ID)] = geoSvcCell{country: it.Country}
			}
		}
	}
	for id, list := range states {
		c := geoSvcCell{state: geoMergeState(list), country: countries[id]}
		if c.country == "" {
			c.country = regions[id]
		}
		if c.state == model.GeoStatePartial {
			c.note = geoServiceNote(id, items)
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

// geoServiceTitle — название сервиса для пользователя: своё или стандартное.
func geoServiceTitle(cfg model.GeoCheckConfig, it model.AdminGeoItem) string {
	if own := geoServiceView(cfg, it.ID).Name; own != "" {
		return own
	}
	return it.Name
}

// geoSource — то, у чего можно спросить про сервер: сервис или геобаза (base).
type geoSource struct {
	id, title string
	base      bool
	// checks — доступ проверяется, а не только страна; hidden — админ скрыл
	// сервис в «Сервисы»; shown — источник есть во включённом блоке.
	checks, hidden, shown bool
}

// geoSources — сервисы, затем страна большинства и геобазы. Выключенных в «Что
// показывать» нет.
func geoSources(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport) []geoSource {
	services := map[string]geoSource{}
	var bases []geoSource
	for _, block := range geoCatalog(lang, reports) {
		for _, it := range block.Items {
			if !cfg.ItemOn(block.ID, it.ID) {
				continue
			}
			id, shown := geoSourceID(block.ID, it.ID), cfg.BlockOn(block.ID)
			switch block.ID {
			case model.GeoBlockAI, model.GeoBlockAccess, model.GeoBlockServices:
				s := services[id]
				services[id] = geoSource{id: id, checks: s.checks || block.ID != model.GeoBlockServices, shown: s.shown || shown}
			case model.GeoBlockCountry, model.GeoBlockGeoIP:
				bases = append(bases, geoSource{id: id, title: geoShownName(lang, cfg, block.ID, model.GeoItem{ID: it.ID, Name: it.Name}), base: true, shown: shown})
			}
		}
	}
	var out []geoSource
	for _, it := range geoServiceCatalog(lang, cfg, reports) {
		if s, ok := services[it.ID]; ok {
			s.title, s.hidden = geoServiceTitle(cfg, it), geoServiceView(cfg, it.ID).Hidden
			out = append(out, s)
		}
	}
	return append(out, bases...)
}

// geoBoard — сервисы и геобазы на серверах человека: из него складываются все
// экраны.
type geoBoard struct {
	lang    string
	cfg     model.GeoCheckConfig
	servers []geoServer
	// cells — ответы источников о каждом из servers.
	cells   []map[string]geoSvcCell
	sources []geoSource
}

func newGeoBoard(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport, servers []geoServer) geoBoard {
	b := geoBoard{lang: lang, cfg: cfg, servers: servers, sources: geoSources(lang, cfg, reports)}
	for _, s := range servers {
		b.cells = append(b.cells, geoCells(cfg, s.report))
	}
	return b
}

// newGeoWideBoard — то же без оглядки на блоки из «Что показывать»: экраны
// конструктора и уведомления сами знают, о чём спрашивать.
func newGeoWideBoard(lang string, cfg model.GeoCheckConfig, reports map[string]model.GeoReport, servers []geoServer) geoBoard {
	cfg.Blocks = model.GeoBlocks
	return newGeoBoard(lang, cfg, reports, servers)
}

// name — название источника без эмодзи.
func (b geoBoard) name(id string) string {
	for _, s := range b.sources {
		if s.id == id {
			_, name := splitIcon(s.title)
			return name
		}
	}
	return id
}

func (b geoBoard) cell(i int, id string) geoSvcCell {
	if c, ok := b.cells[i][id]; ok {
		return c
	}
	return geoSvcCell{state: model.GeoStateUnknown}
}

// word — состояние словами: чем сервис ограничен, если это известно.
func (b geoBoard) word(c geoSvcCell) (text, tone string) {
	text, tone = geoStateWord(b.lang, c.state)
	if c.note != "" {
		text = i18n.T(b.lang, c.note)
	}
	return text, tone
}

// geoNamed — итог под названием сервера.
type geoNamed struct {
	name, state, note string
	risk              int
	off               bool
}

// byName сводит выходы к названиям серверов: у хоста их бывает несколько, и
// разные ответы — это «с ограничениями».
func (b geoBoard) byName(state func(i int) (state, note string)) []geoNamed {
	var out []geoNamed
	for i, s := range b.servers {
		state, note := state(i)
		if state == "" {
			state = model.GeoStateUnknown
		}
		risk := geoRisk(s.report)
		for _, h := range s.hosts {
			at := slices.IndexFunc(out, func(n geoNamed) bool { return n.name == h.name })
			if at < 0 {
				out = append(out, geoNamed{name: h.name, state: state, note: note, risk: risk, off: h.off})
				continue
			}
			n := &out[at]
			n.risk, n.off = max(n.risk, risk), n.off || h.off
			merged := geoMergeState([]string{n.state, state})
			switch merged {
			case n.state:
				continue
			case state:
				n.note = note
			default:
				n.note, _ = geoStateWord(b.lang, merged)
			}
			n.state = merged
		}
	}
	return out
}

func (b geoBoard) service(id string) []geoNamed {
	return b.byName(func(i int) (string, string) {
		c := b.cell(i, id)
		text, _ := b.word(c)
		return c.state, text
	})
}

// geoOldest — самая давняя проверка среди серверов.
func geoOldest(servers []geoServer) string {
	return slices.MinFunc(servers, func(x, y geoServer) int { return strings.Compare(x.report.CheckedAt, y.report.CheckedAt) }).report.CheckedAt
}

// page — заголовок сервиса или подборки и итог по серверам; works — какие
// состояния считать рабочими.
func (b geoBoard) page(id, title string, list []geoNamed, works ...string) web.MiniGeoServiceDTO {
	dto := web.MiniGeoServiceDTO{ID: id, Title: title, Total: len(list)}
	dto.Icon, dto.Name = splitIcon(title)
	for _, n := range list {
		if slices.Contains(works, n.state) {
			dto.Works++
		}
	}
	oldest := geoOldest(b.servers)
	dto.Checked, dto.Stale = geoDate(oldest), geoStale(b.lang, oldest)
	return dto
}

// shows — показывать ли серверы с таким состоянием.
func (b geoBoard) shows(state string) bool {
	return (state != model.GeoStateNo || !b.cfg.View.HideNo) && (state != model.GeoStateUnknown || !b.cfg.View.HideUnknown)
}

// serviceList — показываемые сервисы. Сервис, о котором ни на одном сервере
// ничего не известно, пропускается.
func (b geoBoard) serviceList() []web.MiniGeoServiceDTO {
	var out []web.MiniGeoServiceDTO
	if len(b.servers) == 0 {
		return out
	}
	for _, src := range b.sources {
		if src.base || src.hidden {
			continue
		}
		groups, known, checks := b.serviceGroups(src.id)
		if !known {
			continue
		}
		list := b.service(src.id)
		dto := b.page(src.id, src.title, list, model.GeoStateYes, model.GeoStatePartial)
		dto.Groups, dto.Checks = groups, checks
		if checks {
			dto.Advice = b.advice(list, true)
		}
		out = append(out, dto)
	}
	return out
}

// serviceGroups раскладывает серверы по группам: страны (сначала те, где
// серверов больше), «доступно» без страны, «недоступно», «не проверено».
// checks — доступ к сервису проверяется, а не только страна.
func (b geoBoard) serviceGroups(id string) (groups []web.MiniGeoGroupDTO, known, checks bool) {
	open := web.MiniGeoGroupDTO{Title: i18n.T(b.lang, "geo.svc_yes")}
	closed := web.MiniGeoGroupDTO{Title: i18n.T(b.lang, "geo.svc_no")}
	unknown := web.MiniGeoGroupDTO{Title: i18n.T(b.lang, "geo.svc_unknown")}
	var countries []web.MiniGeoGroupDTO
	for i, s := range b.servers {
		c := b.cell(i, id)
		_, found := b.cells[i][id]
		known = known || c.state != model.GeoStateUnknown || c.country != ""
		checks = checks || (found && c.state != "")
		country := geoCountry(b.lang, c.country)
		group := &open
		switch {
		case c.state == model.GeoStateNo:
			group = &closed
		case c.state == model.GeoStateUnknown:
			group = &unknown
		case country != nil && b.cfg.View.Group == model.GeoGroupCountry:
			at := slices.IndexFunc(countries, func(g web.MiniGeoGroupDTO) bool { return g.Country.Code == country.Code })
			if at < 0 {
				at = len(countries)
				countries = append(countries, web.MiniGeoGroupDTO{Country: country})
			}
			group = &countries[at]
		}
		for _, name := range s.names() {
			row := web.MiniGeoRowDTO{Name: name}
			row.Text, row.Tone = b.word(c)
			if group.Country == nil {
				row.Country = country
			}
			if !slices.ContainsFunc(group.Rows, func(r web.MiniGeoRowDTO) bool { return r.Name == name }) {
				group.Rows = append(group.Rows, row)
			}
		}
	}
	slices.SortStableFunc(countries, func(x, y web.MiniGeoGroupDTO) int { return len(y.Rows) - len(x.Rows) })
	groups = append(countries, open)
	if b.shows(model.GeoStateNo) {
		groups = append(groups, closed)
	}
	if b.shows(model.GeoStateUnknown) {
		groups = append(groups, unknown)
	}
	return slices.DeleteFunc(groups, func(g web.MiniGeoGroupDTO) bool { return len(g.Rows) == 0 }), known, checks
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

// geoServiceText — сервис сообщением бота.
func geoServiceText(lang string, s web.MiniGeoServiceDTO) string {
	text := geoJoin(geoJoin(i18n.T(lang, "geo.svc", html.EscapeString(s.Title), s.Checked), "\n", s.Stale), "\n\n", s.Advice)
	if len(s.Groups) == 0 {
		return text + "\n\n" + i18n.T(lang, "geo.svc_empty")
	}
	return geoGroupsText(lang, text, s.Groups, func(r web.MiniGeoRowDTO) string { return geoNamedRow(lang, r, geoFlag(r.Country)) })
}

// geoJoin дописывает к тексту часть, если она есть.
func geoJoin(text, sep, part string) string {
	if part == "" {
		return text
	}
	return text + sep + part
}

// geoTextMax — предел сообщения с запасом: у Telegram их 4096 знаков.
const geoTextMax = 3500

func geoTextLen(text string) int { return utf8.RuneCountInString(stripHTMLTags(text)) }

// geoGroupsText — группы строк под заголовком text. Серверов у подписки бывает
// сколько угодно, а у сообщения Telegram есть предел: не вошедшие считаются.
func geoGroupsText(lang, text string, groups []web.MiniGeoGroupDTO, row func(r web.MiniGeoRowDTO) string) string {
	used, left := geoTextLen(text), 0
	for _, g := range groups {
		head := g.Title
		if g.Country != nil {
			head = geoTidy(i18n.T(lang, "geo.svc_country", g.Country.Flag, html.EscapeString(g.Country.Name)))
		}
		for i, r := range g.Rows {
			line := geoTidy(row(r))
			if i == 0 {
				line = "\n" + head + "\n" + line
			}
			if left > 0 || used+geoTextLen(line) > geoTextMax {
				left++
				continue
			}
			used += geoTextLen(line) + 1
			text += "\n" + line
		}
	}
	if left > 0 {
		text += "\n\n" + i18n.T(lang, "geo.svc_more", left)
	}
	return text
}

// geoNamedRow — строка группы; country — что сказать о её стране.
func geoNamedRow(lang string, r web.MiniGeoRowDTO, country string) string {
	name := html.EscapeString(r.Name)
	switch {
	case r.Tone == "" && r.Text == "":
		return i18n.T(lang, "geo.svc_row", i18n.T(lang, "geo.i_country"), name, country)
	case r.Tone == web.GeoToneWarn:
		return i18n.T(lang, "geo.svc_row_note", geoIcon(lang, r.Tone), name, country, html.EscapeString(r.Text))
	}
	return i18n.T(lang, "geo.svc_row", geoIcon(lang, r.Tone), name, country)
}

// geoServiceLabel — кнопка сервиса. Сколько серверов его пускают, известно,
// только если доступ проверялся.
func geoServiceLabel(lang string, s web.MiniGeoServiceDTO) string {
	if !s.Checks {
		return truncRunes(s.Title, model.GeoNameMax)
	}
	return i18n.T(lang, "geo.svc_btn", truncRunes(s.Title, model.GeoNameMax), s.Works, s.Total)
}

// geoModeTab — название вида для пользователя.
func geoModeTab(lang string, v model.GeoView, mode string) string {
	switch mode {
	case model.GeoModeServices:
		return i18n.T(lang, "geo.tab_services")
	case model.GeoModeServers:
		return i18n.T(lang, "geo.tab_servers")
	}
	s, _ := v.Screen(mode)
	return geoScreenTitle(lang, s)
}

// showGeoServices — список подборок и сервисов или один из них (id).
func (a *App) showGeoServices(ctx context.Context, chatID int64, servers []geoServer, id string, foot [][]models.InlineKeyboardButton) {
	lang, cfg := a.lang(chatID), a.geoCfg()
	b := newGeoBoard(lang, cfg, a.geoReports(ctx), servers)
	services, sets := b.serviceList(), b.setList()
	for _, s := range slices.Concat(sets, services) {
		if s.ID != id {
			continue
		}
		rows := [][]models.InlineKeyboardButton{navBack(lang, cbGeo+":m:"+model.GeoModeServices)}
		if watch := a.geoWatchButton(ctx, chatID, s.ID, cbGeo+":w:"+s.ID); watch != nil {
			rows = slices.Insert(rows, 0, watch)
		}
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, geoServiceText(lang, s), rows)
		return
	}
	if len(services) == 0 {
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "geo.none"), foot)
		return
	}
	var rows [][]models.InlineKeyboardButton
	for _, s := range sets {
		rows = append(rows, []models.InlineKeyboardButton{btn(geoServiceLabel(lang, s), cbGeo+":s:"+s.ID)})
	}
	var buttons []models.InlineKeyboardButton
	for _, s := range services {
		if data := cbGeo + ":s:" + s.ID; len(data) <= cbMaxLen {
			buttons = append(buttons, btn(geoServiceLabel(lang, s), data))
		}
	}
	rows = slices.AppendSeq(rows, slices.Chunk(buttons, cfg.View.Columns))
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
		TabTable:     i18n.T(lang, "geo.tab_table"), HintTable: i18n.T(lang, "geo.web_table_hint"), PickSet: i18n.T(lang, "geo.web_sets"),
		WatchOn: i18n.T(lang, "geo.watch_on"), WatchOff: i18n.T(lang, "geo.watch_off"),
		WatchTitle: i18n.T(lang, "geo.btn_watch"), WatchHint: i18n.T(lang, "geo.web_watch_hint"),
	}
}

// miniGeoDTO — страница раздела.
func miniGeoDTO(b geoBoard) web.MiniGeoDTO {
	lang := b.lang
	dto := web.MiniGeoDTO{Servers: []web.MiniGeoServerDTO{}, Services: []web.MiniGeoServiceDTO{}, Modes: b.cfg.ShownModes(), Texts: geoWebTexts(lang)}
	if slices.Contains(dto.Modes, model.GeoModeServers) {
		marks, legend := b.marks()
		dto.Marks = geoPlain(legend)
		for i, s := range b.servers {
			dto.Servers = append(dto.Servers, web.MiniGeoServerDTO{ID: s.exit, Names: s.names(), Marks: marks[i],
				Checked: i18n.T(lang, "geo.web_checked", geoDate(s.report.CheckedAt)), Stale: geoPlain(geoStale(lang, s.report.CheckedAt)), Blocks: geoBlocks(lang, b.cfg, s.report)})
		}
	}
	for _, m := range dto.Modes {
		if s, ok := b.cfg.View.Screen(m); ok {
			dto.Screens = append(dto.Screens, geoScreenTab(lang, s))
		}
	}
	services := b.serviceList()
	if !b.cfg.View.HideTable {
		dto.Table = b.table(services)
	}
	if slices.Contains(dto.Modes, model.GeoModeServices) {
		dto.Services, dto.Sets = append(dto.Services, services...), b.setList()
	}
	for _, list := range [][]web.MiniGeoServiceDTO{dto.Services, dto.Sets} {
		for i := range list {
			s := &list[i]
			s.Checked, s.Stale, s.Advice = i18n.T(lang, "geo.web_checked", s.Checked), geoPlain(s.Stale), geoPlain(s.Advice)
			if s.Checks {
				s.Count = i18n.T(lang, "geo.web_count", s.Works, s.Total)
			}
			for g := range s.Groups {
				s.Groups[g].Title = geoPlain(s.Groups[g].Title)
			}
		}
	}
	return dto
}

// geoPlain — строка сообщения для страницы: без разметки.
func geoPlain(s string) string { return html.UnescapeString(stripHTMLTags(s)) }

// geoAllServers — серверы человека, у которого есть все сквады панели.
func (a *App) geoAllServers(ctx context.Context) ([]geoServer, error) {
	topo, err := a.geoTopology(ctx, false)
	if topo == nil {
		return nil, err
	}
	squads := make([]string, 0, len(topo.squads))
	for _, s := range topo.squads {
		squads = append(squads, s.UUID)
	}
	return geoServers(a.geoCfg(), topo, a.geoReports(ctx), squads), nil
}

// AdminWebGeoPreview — страница пользователя, у которого есть все серверы
// панели, с сохранёнными настройками.
func (a *App) AdminWebGeoPreview(ctx context.Context) (web.AdminGeoPreview, error) {
	servers, err := a.geoAllServers(ctx)
	if err != nil {
		return web.AdminGeoPreview{}, err
	}
	lang, cfg := a.botLang(), a.geoCfg()
	return web.AdminGeoPreview{Button: i18n.T(lang, "btn.geocheck"), Style: menuStyleValue(cfg.View.ButtonStyle),
		Page: miniGeoDTO(newGeoBoard(lang, cfg, a.geoReports(ctx), servers))}, nil
}
