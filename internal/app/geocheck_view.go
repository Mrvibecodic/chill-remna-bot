package app

import (
	"context"
	"html"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/assets"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
	"remnabot/internal/web"
)

// Экран «Сервисы и страны»: один и тот же набор строк для чата, мини-аппа и
// кабинета.

// geoServer — серверы подписки с общим выходом: сервисы видят их одинаково.
type geoServer struct {
	exit   string
	hosts  []geoHost
	report model.GeoReport
}

// geoHost — сервер подписки. off — сейчас не на связи: такой не советуют.
type geoHost struct {
	id, name string
	off      bool
}

// names — названия серверов без повторов.
func (s geoServer) names() []string {
	var out []string
	for _, h := range s.hosts {
		if !slices.Contains(out, h.name) {
			out = append(out, h.name)
		}
	}
	return out
}

// geoUserServers — серверы, доступные человеку прямо сейчас. ok=false —
// действующей подписки нет; err — панель не ответила.
func (a *App) geoUserServers(ctx context.Context, tgID int64) (servers []geoServer, ok bool, err error) {
	ctx = remnawave.WithLookupMemo(ctx)
	panel := a.panelClient()
	if panel == nil {
		return nil, false, nil
	}
	snap, found, err := panel.SubscriptionSnapshot(ctx, tgID)
	if err != nil {
		return nil, false, err
	}
	if !found || !geoSubLive(snap.Status, snap.ExpireAt) {
		return nil, false, nil
	}
	squads := slices.Clone(snap.InternalSquads)
	// Серверы доп-подписки человек видит в приложении вместе с основными.
	if add, ok := a.addSubStatus(ctx, tgID); ok && !add.Exhausted && geoSubLive(add.Status, add.ExpireAt) {
		squads = append(squads, add.InternalSquads...)
	}
	topo, err := a.geoTopology(ctx, false)
	if topo == nil {
		return nil, true, err
	}
	return geoServers(a.geoCfg(), topo, a.geoReports(ctx), squads), true, nil
}

// geoSubLive — подписка действует: не отключена, не истекла, трафик есть.
func geoSubLive(status, expireAt string) bool {
	return !strings.EqualFold(status, remnawave.StatusDisabled) && subDeadKey(status, expireAt) == ""
}

// geoServers раскладывает хосты сквадов по выходным нодам. Хосты без отчёта
// пропускаются: показать по ним нечего.
func geoServers(cfg model.GeoCheckConfig, topo *geoTopo, reports map[string]model.GeoReport, squads []string) []geoServer {
	var out []geoServer
	at, down := map[string]int{}, map[string]bool{}
	for _, n := range topo.nodes {
		down[n.UUID] = !n.Connected
	}
	for _, h := range servedHosts(topo.squads, topo.hosts, squads) {
		name := geoHostName(h)
		if name == "" {
			continue
		}
		exits, _ := geoHostExits(cfg, topo, h)
		nodes, _ := topo.hostNodes(h)
		off := slices.ContainsFunc(nodes, func(n remnawave.Node) bool { return !n.Connected }) || slices.ContainsFunc(exits, func(id string) bool { return down[id] })
		for _, exit := range exits {
			r, ok := reports[exit]
			if !ok || r.CheckedAt == "" {
				continue
			}
			i, seen := at[exit]
			if !seen {
				i = len(out)
				at[exit] = i
				out = append(out, geoServer{exit: exit, report: r})
			}
			out[i].hosts = append(out[i].hosts, geoHost{id: h.UUID, name: name, off: off})
		}
	}
	return out
}

// hostNodes — ноды, на которые попадает клиент этого хоста. Инбаунд профиля
// бывает включён на нескольких нодах, а связь хоста с нодами в панели —
// необязательная пометка, поэтому: единственная нода с этим инбаундом, иначе —
// отмеченные у хоста, иначе — с тем же адресом (как написан или по DNS).
// ok=false — выбрать не по чему, возвращаются все ноды с инбаундом.
func (t *geoTopo) hostNodes(h remnawave.Host) (nodes []remnawave.Node, ok bool) {
	var active, marked, same []remnawave.Node
	addrs := geoHostAddrs(h)
	ips := t.addrIPs(addrs)
	for _, n := range t.nodes {
		if n.Disabled || !slices.ContainsFunc(n.Inbounds, func(ib remnawave.NodeInbound) bool { return ib.UUID == h.InboundUUID }) {
			continue
		}
		active = append(active, n)
		if slices.Contains(h.Nodes, n.UUID) {
			marked = append(marked, n)
		}
		own := strings.ToLower(n.Address)
		known := append(t.addrIPs([]string{own}), n.IPs...)
		if slices.Contains(addrs, own) || slices.ContainsFunc(ips, func(ip string) bool { return slices.Contains(known, ip) }) {
			same = append(same, n)
		}
	}
	switch {
	case len(active) < 2:
		return active, true
	case len(marked) > 0:
		return marked, true
	case len(same) > 0:
		return same, true
	}
	return active, false
}

// addrIPs — IP адресов: сами IP и то, что отдал DNS по доменам.
func (t *geoTopo) addrIPs(addrs []string) []string {
	var out []string
	for _, addr := range addrs {
		if net.ParseIP(addr) != nil {
			out = append(out, addr)
		}
		out = append(out, t.ips[addr]...)
	}
	return out
}

// geoHostAddrs — адреса хоста: их бывает несколько через запятую, а звёздочку
// панель заменяет случайной строкой.
func geoHostAddrs(h remnawave.Host) []string {
	var out []string
	for addr := range strings.SplitSeq(h.Address, ",") {
		addr = strings.ToLower(strings.Trim(strings.TrimSpace(addr), "[]"))
		if addr = strings.ReplaceAll(addr, "*", "a"); addr != "" {
			out = append(out, addr)
		}
	}
	return out
}

// geoHostExits — выходные ноды хоста. Если ноду хоста не определить, а выходы
// у возможных нод разные, ok=false: чужой отчёт хуже, чем никакого.
func geoHostExits(cfg model.GeoCheckConfig, topo *geoTopo, h remnawave.Host) (exits []string, ok bool) {
	nodes, sure := topo.hostNodes(h)
	hidden := false
	for _, n := range nodes {
		exit := cfg.ExitOf(n.UUID, h.InboundUUID)
		if exit == "" {
			hidden = true
		} else if !slices.Contains(exits, exit) {
			exits = append(exits, exit)
		}
	}
	if !sure && (len(exits) > 1 || (hidden && len(exits) > 0)) {
		return nil, false
	}
	return exits, true
}

// geoUnlinked — хосты, которые не показываются, потому что неизвестна их нода.
func geoUnlinked(cfg model.GeoCheckConfig, topo *geoTopo) []string {
	out := []string{}
	for _, h := range topo.hosts {
		name := geoHostName(h)
		if name == "" || slices.Contains(out, name) {
			continue
		}
		if _, ok := geoHostExits(cfg, topo, h); !ok {
			out = append(out, name)
		}
	}
	return out
}

// geoHostItems — серверы, которые видят пользователи, для списков админки.
func geoHostItems(topo *geoTopo) []model.AdminGeoItem {
	out := []model.AdminGeoItem{}
	for _, h := range topo.hosts {
		if name := geoHostName(h); name != "" {
			out = append(out, model.AdminGeoItem{ID: h.UUID, Name: name})
		}
	}
	return out
}

// geoSeenCountries — страны, которые встретились в отчётах, по алфавиту.
func geoSeenCountries(lang string, reports map[string]model.GeoReport) []model.AdminGeoItem {
	seen := map[string]bool{}
	out := []model.AdminGeoItem{}
	for _, r := range reports {
		for _, items := range r.Blocks {
			for _, it := range items {
				if c := geoCountry(lang, it.Country); c != nil && !seen[c.Code] {
					seen[c.Code] = true
					out = append(out, model.AdminGeoItem{ID: c.Code, Name: c.Flag + " " + c.Name})
				}
			}
		}
	}
	slices.SortFunc(out, func(x, y model.AdminGeoItem) int { return strings.Compare(x.Name, y.Name) })
	return out
}

var geoHostVar = regexp.MustCompile(`\{\{[^}]*\}\}`)

// geoHostName — название хоста, как его видит человек в приложении. Хосты без
// настоящего адреса, а также с переменными панели и без флага — служебные
// строки («Осталось дней: …»), а не серверы.
func geoHostName(h remnawave.Host) string {
	remark := strings.TrimSpace(h.Remark)
	if h.Disabled || h.Hidden || !slices.ContainsFunc(geoHostAddrs(h), geoRealAddr) {
		return ""
	}
	if !strings.Contains(remark, "{{") {
		return remark
	}
	if flag, _ := splitFlag(remark); flag == "" {
		return ""
	}
	return strings.Join(strings.Fields(geoHostVar.ReplaceAllString(remark, "")), " ")
}

// geoRealAddr — по адресу можно подключиться, это не заглушка вроде 0.0.0.0.
func geoRealAddr(addr string) bool {
	if ip := net.ParseIP(addr); ip != nil {
		return !ip.IsUnspecified() && !ip.IsLoopback()
	}
	return addr != "localhost"
}

// geoNames — названия проверок, которые в отчёте звучат непонятно: [русское,
// английское].
var geoNames = map[string][2]string{
	"access:google_captcha": {"Поиск Google без капчи", "Google Search without captcha"},
	"access:spotify_signup": {"Регистрация в Spotify", "Spotify sign-up"},
	"access:reddit_guest":   {"Reddit без входа", "Reddit without login"},
	"country:consensus":     {"Страна сервера", "Server country"},
	"reputation:type":       {"Тип адреса", "Address type"},
	"reputation:risk":       {"Риск", "Risk"},
	"reputation:flags":      {"Признаки", "Flags"},
}

// geoValues — типы и признаки адреса: [русское, английское].
var geoValues = map[string][2]string{
	"hosting":     {"дата-центр", "data center"},
	"residential": {"домашний", "residential"},
	"business":    {"корпоративный", "business"},
	"wireless":    {"мобильный", "mobile"},
	"education":   {"учебный", "education"},
	"proxy":       {"прокси", "proxy"},
	"vpn":         {"VPN", "VPN"},
	"tor":         {"Tor", "Tor"},
	"scraper":     {"сбор данных", "scraper"},
	"compromised": {"взломан", "compromised"},
}

func geoWord(lang string, pair [2]string) string {
	if lang == "en" {
		return pair[1]
	}
	return pair[0]
}

func geoItemName(lang, block string, it model.GeoItem) string {
	if pair, ok := geoNames[model.GeoItemKey(block, it.ID)]; ok {
		return geoWord(lang, pair)
	}
	if it.Name != "" {
		return it.Name
	}
	return it.ID
}

// geoFlagWords — признаки репутации словами.
func geoFlagWords(lang string, flags []string) []string {
	out := make([]string, 0, len(flags))
	for _, f := range flags {
		out = append(out, geoValue(lang, f))
	}
	return out
}

func geoValue(lang, v string) string {
	if pair, ok := geoValues[v]; ok {
		return geoWord(lang, pair)
	}
	return v
}

func geoCountry(lang, code string) *web.MiniCountryDTO {
	if len(code) != 2 {
		return nil
	}
	c := country{Code: code, Name: strings.ToUpper(code),
		Flag: string([]rune{0x1F1E6 + rune(code[0]-'a'), 0x1F1E6 + rune(code[1]-'a')})}
	return &web.MiniCountryDTO{Flag: c.Flag, Code: c.Code, Name: c.label(lang)}
}

// geoBlockTitle — заголовок блока.
func geoBlockTitle(lang, block string) string { return i18n.T(lang, "geo.b_"+block) }

// geoShownName — название строки для пользователя: своё, если админ его задал.
func geoShownName(lang string, cfg model.GeoCheckConfig, block string, it model.GeoItem) string {
	if name := cfg.View.Names[model.GeoItemKey(block, it.ID)]; name != "" {
		return name
	}
	return geoItemName(lang, block, it)
}

// geoBlocks — включённые админом блоки и строки отчёта.
func geoBlocks(lang string, cfg model.GeoCheckConfig, r model.GeoReport) []web.MiniGeoBlockDTO {
	var out []web.MiniGeoBlockDTO
	for _, block := range cfg.Blocks {
		items := slices.DeleteFunc(slices.Clone(r.Blocks[block]), func(it model.GeoItem) bool { return !cfg.ItemOn(block, it.ID) })
		if len(items) == 0 {
			continue
		}
		b := web.MiniGeoBlockDTO{ID: block, Title: geoBlockTitle(lang, block)}
		switch block {
		case model.GeoBlockServices, model.GeoBlockGeoIP:
			b.Rows = geoCountryRows(lang, cfg, block, items)
		default:
			for _, it := range items {
				b.Rows = append(b.Rows, geoRow(lang, cfg, block, it))
			}
		}
		out = append(out, b)
	}
	return out
}

// geoCountryRows — сервисы, сгруппированные по стране; страна, которую видит
// большинство, — первой.
func geoCountryRows(lang string, cfg model.GeoCheckConfig, block string, items []model.GeoItem) []web.MiniGeoRowDTO {
	names := map[string][]string{}
	var codes []string
	for _, it := range items {
		if names[it.Country] == nil {
			codes = append(codes, it.Country)
		}
		names[it.Country] = append(names[it.Country], geoShownName(lang, cfg, block, it))
	}
	slices.SortStableFunc(codes, func(x, y string) int { return len(names[y]) - len(names[x]) })
	rows := make([]web.MiniGeoRowDTO, 0, len(codes))
	for _, code := range codes {
		row := web.MiniGeoRowDTO{Text: strings.Join(names[code], ", "), Country: geoCountry(lang, code)}
		if row.Country != nil {
			row.Name = row.Country.Name
		}
		rows = append(rows, row)
	}
	return rows
}

func geoRow(lang string, cfg model.GeoCheckConfig, block string, it model.GeoItem) web.MiniGeoRowDTO {
	row := web.MiniGeoRowDTO{Name: geoShownName(lang, cfg, block, it), Country: geoCountry(lang, it.Country)}
	switch block {
	case model.GeoBlockCountry:
		if row.Country != nil {
			row.Name = row.Country.Name
		}
		row.Text = i18n.T(lang, "geo.share", it.Percent)
		return row
	case model.GeoBlockReputation:
		switch it.ID {
		case "risk":
			row.Text = i18n.T(lang, "geo.risk", it.Percent)
			row.Tone = []string{web.GeoToneOK, web.GeoToneWarn, web.GeoToneBad}[geoRiskStep(it.Percent)]
		case "flags":
			row.Text, row.Tone = i18n.T(lang, "geo.flags_none"), web.GeoToneOK
			if it.Value != "" {
				row.Text, row.Tone = strings.Join(geoFlagWords(lang, strings.Split(it.Value, ",")), ", "), web.GeoToneWarn
			}
		default:
			row.Text = geoValue(lang, it.Value)
		}
		return row
	case model.GeoBlockPath:
		if it.State == model.GeoStateYes {
			row.Text, row.Tone = i18n.T(lang, "geo.ms", it.MS), web.GeoToneOK
		} else {
			row.Text, row.Tone = i18n.T(lang, "geo.no_answer"), web.GeoToneBad
		}
		return row
	}
	row.Text, row.Tone = geoStateWord(lang, it.State)
	if note := geoItemNote(it); note != "" {
		row.Text = i18n.T(lang, note)
	}
	return row
}

// geoStateWord — состояние сервиса словом и его тон; у пустого состояния слов
// нет.
func geoStateWord(lang, state string) (text, tone string) {
	switch state {
	case "":
		return "", ""
	case model.GeoStateYes:
		return i18n.T(lang, "geo.s_yes"), web.GeoToneOK
	case model.GeoStatePartial:
		return i18n.T(lang, "geo.s_partial"), web.GeoToneWarn
	case model.GeoStateNo:
		return i18n.T(lang, "geo.s_no"), web.GeoToneBad
	}
	return i18n.T(lang, "geo.s_unknown"), ""
}

// geoLine — строка блока для сообщения бота (HTML).
func geoLine(lang, block string, r web.MiniGeoRowDTO) string {
	name, text, flag := html.EscapeString(r.Name), html.EscapeString(r.Text), geoFlag(r.Country)
	line := ""
	switch {
	case block == model.GeoBlockCountry:
		line = i18n.T(lang, "geo.l_country", flag, name, text)
	case block == model.GeoBlockServices || block == model.GeoBlockGeoIP:
		line = i18n.T(lang, "geo.l_services", flag, name, text)
	case block == model.GeoBlockReputation || block == model.GeoBlockPath:
		line = i18n.T(lang, "geo.l_fact", name, text)
	// «Работает» видно по значку, остальное поясняется словами.
	case r.Tone == web.GeoToneOK:
		line = i18n.T(lang, "geo.l_yes", geoIcon(lang, r.Tone), name, flag)
	default:
		line = i18n.T(lang, "geo.l_note", geoIcon(lang, r.Tone), name, flag, text)
	}
	return geoTidy(line)
}

func geoDate(raw string) string {
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	return t.In(displayTZ).Format("02.01.2006")
}

func (a *App) onGeo(ctx context.Context, chatID int64, val string) {
	action, arg, _ := strings.Cut(val, ":")
	switch action {
	case "list":
		a.showGeo(ctx, chatID, "", "")
	case "m":
		a.showGeo(ctx, chatID, arg, "")
	case "v":
		a.showGeo(ctx, chatID, model.GeoModeServers, arg)
	case "s":
		a.showGeo(ctx, chatID, model.GeoModeServices, arg)
	case "w":
		a.flipGeoWatch(ctx, chatID, arg)
		a.showGeo(ctx, chatID, model.GeoModeServices, arg)
	case "wt":
		a.flipGeoWatch(ctx, chatID, arg)
		a.showGeoWatch(ctx, chatID)
	case "wl":
		a.showGeoWatch(ctx, chatID)
	default:
		a.onGeoFind(ctx, chatID, action, geoSelParse(arg))
	}
}

// geoEnter — серверы человека для экрана раздела; ok=false — показывать нечего,
// и человеку уже сказано почему.
func (a *App) geoEnter(ctx context.Context, chatID int64) (servers []geoServer, ok bool) {
	lang := a.lang(chatID)
	toSub := [][]models.InlineKeyboardButton{navBack(lang, "menu:mysubs")}
	if !a.geoShown(ctx) {
		a.showMySubs(ctx, chatID)
		return nil, false
	}
	servers, live, err := a.geoUserServers(ctx, chatID)
	switch {
	case err != nil:
		a.log.Warn("геочек: экран пользователя", "err", err, "user", chatID)
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "subs.unavailable"), toSub)
	case !live:
		a.showMySubs(ctx, chatID)
	case len(servers) == 0:
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, i18n.T(lang, "geo.none"), toSub)
	default:
		return servers, true
	}
	return nil, false
}

// showGeo — раздел в одном из видов: список серверов или сервисов либо один из
// них (id). Вид не назван или выключен — открывается первый.
func (a *App) showGeo(ctx context.Context, chatID int64, mode, id string) {
	servers, ok := a.geoEnter(ctx, chatID)
	if !ok {
		return
	}
	lang := a.lang(chatID)
	modes := a.geoCfg().ShownModes()
	if !slices.Contains(modes, mode) {
		mode, id = modes[0], ""
	}
	var tabs []models.InlineKeyboardButton
	for _, m := range modes {
		if m != mode {
			tabs = append(tabs, btn(geoModeTab(lang, a.geoCfg().View, m), cbGeo+":m:"+m))
		}
	}
	foot := append(geoPairs(tabs), navBack(lang, "menu:mysubs"))
	if a.geoCanWatch(chatID) {
		foot = slices.Insert(foot, 0, []models.InlineKeyboardButton{btn(i18n.T(lang, "geo.btn_watch"), cbGeo+":wl")})
	}
	switch mode {
	case model.GeoModeServices:
		a.showGeoServices(ctx, chatID, servers, id, foot)
		return
	case model.GeoModeServers:
	default:
		a.showGeoFind(ctx, chatID, servers, mode, foot)
		return
	}
	// Сервер один — его отчёт открывается сразу.
	if len(servers) == 1 {
		id = servers[0].exit
	}
	for _, s := range servers {
		if s.exit != id {
			continue
		}
		back := foot
		if len(servers) > 1 {
			back = [][]models.InlineKeyboardButton{navBack(lang, cbGeo+":m:"+model.GeoModeServers)}
		}
		a.sendKBSection(ctx, chatID, assets.SectionMySubscription, a.geoServerText(lang, s), back)
		return
	}
	rows := make([][]models.InlineKeyboardButton, 0, len(servers)+1)
	marks, legend := newGeoBoard(lang, a.geoCfg(), a.geoReports(ctx), servers).marks()
	text := i18n.T(lang, "geo.list")
	if legend != "" {
		text += "\n\n" + legend
	}
	for i, s := range servers {
		label := geoShortName(s.names())
		if marks[i] != "" {
			label += " · " + marks[i]
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(label, cbGeo+":v:"+s.exit)})
	}
	a.sendKBSection(ctx, chatID, assets.SectionMySubscription, text, append(rows, foot...))
}

// geoShortName — серверы с общим выходом одной подписью: «Германия +2».
func geoShortName(names []string) string {
	label := truncRunes(names[0], 32)
	if n := len(names) - 1; n > 0 {
		label += " +" + strconv.Itoa(n)
	}
	return label
}

// geoTitleNames — сколько серверов называть в заголовке.
const geoTitleNames = 8

// geoTitle — названия серверов для заголовка сообщения: всех сразу у большой
// подписки столько, что сообщение не влезло бы в предел Telegram.
func geoTitle(names []string, limit int) string {
	short := make([]string, 0, limit)
	for _, n := range names[:min(len(names), limit)] {
		short = append(short, truncRunes(n, 60))
	}
	title := strings.Join(short, ", ")
	if rest := len(names) - limit; rest > 0 {
		title += " +" + strconv.Itoa(rest)
	}
	return title
}

func (a *App) geoServerText(lang string, s geoServer) string {
	parts := []string{i18n.T(lang, "geo.server", html.EscapeString(geoTitle(s.names(), geoTitleNames)), geoDate(s.report.CheckedAt))}
	if stale := geoStale(lang, s.report.CheckedAt); stale != "" {
		parts[0] += "\n" + stale
	}
	blocks := geoBlocks(lang, a.geoCfg(), s.report)
	if len(blocks) == 0 {
		parts = append(parts, i18n.T(lang, "geo.empty"))
	}
	for _, b := range blocks {
		lines := []string{"<b>" + html.EscapeString(b.Title) + "</b>"}
		for _, r := range b.Rows {
			lines = append(lines, geoLine(lang, b.ID, r))
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

// MiniGeo — тот же экран для мини-аппа и кабинета.
func (a *App) MiniGeo(ctx context.Context, tgID int64) web.MiniGeoDTO {
	lang, cfg := a.geoWebLang(tgID), a.geoCfg()
	if !a.geoShown(ctx) {
		return miniGeoDTO(newGeoBoard(lang, model.GeoCheckConfig{}, nil, nil))
	}
	servers, _, err := a.geoUserServers(ctx, tgID)
	dto := miniGeoDTO(newGeoBoard(lang, cfg, a.geoReports(ctx), servers))
	dto.Watch = a.geoWatchList(ctx, tgID, lang, servers)
	if err != nil {
		a.log.Warn("геочек: страница пользователя", "err", err, "user", tgID)
		dto.Error = stripHTMLTags(i18n.T(a.lang(tgID), "subs.unavailable"))
	}
	return dto
}

// geoWebLang — язык раздела на страницах. Классический дизайн — только на
// русском, как и названия стран в тарифах.
func (a *App) geoWebLang(tgID int64) string {
	if a.webUICfg().Design == model.WebDesignClassic {
		return i18n.Fallback
	}
	return a.lang(tgID)
}
