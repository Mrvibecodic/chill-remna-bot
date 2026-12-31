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
	"remnabot/internal/remnawave"
)

// Раздел «Интерфейс → 🌍 Геочек» в боте.

const (
	geoNodesPage = 8
	// cbMaxLen — предел callback-данных Telegram.
	cbMaxLen = 64
)

func geoBack(lang, cb string) []models.InlineKeyboardButton {
	return []models.InlineKeyboardButton{btn(i18n.T(lang, "btn.back"), cb), btn(i18n.T(lang, "btn.home"), "menu:home")}
}

func (a *App) showGeoAdmin(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	cfg := a.geoCfg()
	status, toggle := i18n.T(lang, "admin.off"), "geoadm.btn_off"
	if cfg.Enabled {
		status, toggle = i18n.T(lang, "admin.on"), "geoadm.btn_on"
	}
	var blocks []string
	for _, b := range cfg.Blocks {
		blocks = append(blocks, "• "+html.EscapeString(geoBlockTitle(lang, b)))
	}
	shown := i18n.T(lang, "geoadm.no_blocks")
	if len(blocks) > 0 {
		shown = strings.Join(blocks, "\n")
	}
	text := i18n.T(lang, "geoadm.title", status, cfg.Days, shown, a.geoNodesState(ctx, lang, cfg))
	a.sendIfaceKB(ctx, chatID, text, [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, toggle), "gadm:toggle")},
		{btn(i18n.T(lang, "geoadm.btn_look"), "gadm:look")},
		{btn(i18n.T(lang, "geoadm.btn_blocks"), "gadm:blocks")},
		{btn(i18n.T(lang, "geoadm.btn_nodes"), "gadm:nodes:0"), btn(i18n.T(lang, "geoadm.btn_days"), "gadm:days")},
		{btn(i18n.T(lang, "geoadm.btn_run"), "gadm:run")},
		geoBack(lang, "menu:iface"),
	})
}

// geoNodesState — строка о проверке нод: идёт, сколько проверено, сколько со
// сбоем.
func (a *App) geoNodesState(ctx context.Context, lang string, cfg model.GeoCheckConfig) string {
	if running, done, total := a.geoProgress(); running {
		return i18n.T(lang, "geoadm.running", done, total)
	}
	topo, err := a.geoTopology(ctx, false)
	reason := ""
	if e := a.geoNodesErr(err); e != "" {
		reason = "\n" + i18n.T(lang, "geoadm.no_nodes", html.EscapeString(truncRunes(e, geoErrMax)))
	}
	if topo == nil {
		return strings.TrimSpace(reason)
	}
	need, reports := geoNeeded(cfg, topo.nodes), a.geoReports(ctx)
	total, ok, failed := 0, 0, 0
	for _, n := range topo.nodes {
		if !need[n.UUID] || n.Disabled {
			continue
		}
		total++
		if r := reports[n.UUID]; r.CheckedAt != "" {
			ok++
		}
		if reports[n.UUID].Error != "" {
			failed++
		}
	}
	text := i18n.T(lang, "geoadm.checked", ok, total)
	if failed > 0 {
		text += i18n.T(lang, "geoadm.failed", failed)
	}
	return text + reason
}

// geoEdited показывает экран после правки, а при сбое записи — сообщает.
func (a *App) geoEdited(ctx context.Context, chatID int64, edit func(*model.GeoCheckConfig), show func()) {
	err := a.editGeo(ctx, func(g *model.GeoCheckConfig) error {
		edit(g)
		return nil
	})
	a.interfaceConfigSaved(ctx, chatID, err)
	if err == nil {
		show()
	}
}

func geoFlip(list []string, v string) []string {
	if i := slices.Index(list, v); i >= 0 {
		return slices.Delete(slices.Clone(list), i, i+1)
	}
	return append(slices.Clone(list), v)
}

// geoFlipBlock включает блок на его обычное место: за включёнными блоками,
// которые стоят раньше него в model.GeoBlocks.
func geoFlipBlock(list []string, block string) []string {
	if slices.Contains(list, block) {
		return geoFlip(list, block)
	}
	at := 0
	for i, b := range list {
		if slices.Index(model.GeoBlocks, b) < slices.Index(model.GeoBlocks, block) {
			at = i + 1
		}
	}
	return slices.Insert(slices.Clone(list), at, block)
}

func (a *App) onGeoAdmin(ctx context.Context, chatID int64, val string) {
	lang := a.lang(chatID)
	action, arg, _ := strings.Cut(val, ":")
	ui := a.getUI(chatID)
	switch action {
	case "toggle":
		a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { g.Enabled = !g.Enabled }, func() { a.showGeoAdmin(ctx, chatID) })
	case "days":
		ui.adminInput = "geo_days"
		a.askInput(ctx, chatID, i18n.T(lang, "geoadm.ask_days", model.GeoMaxDays), "menu:geo")
	case "run":
		a.geoCheckNow()
		setTelegramAuditStatus(ctx, telegramAuditAccepted)
		a.showGeoAdmin(ctx, chatID)
	case "blocks":
		a.showGeoBlocks(ctx, chatID)
	case "b":
		if slices.Contains(model.GeoBlocks, arg) {
			a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { g.Blocks = geoFlipBlock(g.Blocks, arg) }, func() { a.showGeoItems(ctx, chatID, arg) })
		}
	case "items":
		a.showGeoItems(ctx, chatID, arg)
	case "i":
		if block, item, ok := strings.Cut(arg, ":"); ok && item != "" && slices.Contains(model.GeoBlocks, block) {
			a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { g.Hidden = geoFlip(g.Hidden, arg) }, func() { a.showGeoItems(ctx, chatID, block) })
		}
	case "nodes":
		page, _ := strconv.Atoi(arg)
		a.showGeoNodes(ctx, chatID, page)
	case "n":
		ui.geoNode, ui.geoInbound = arg, ""
		a.showGeoNode(ctx, chatID)
	case "ib":
		ui.geoInbound = arg
		a.showGeoExits(ctx, chatID, 0)
	case "x":
		page, _ := strconv.Atoi(arg)
		a.showGeoExits(ctx, chatID, page)
	case "set":
		a.setGeoExit(ctx, chatID, arg)
	default:
		a.onGeoLook(ctx, chatID, action, arg)
	}
}

// showGeoBlocks — блоки экрана пользователя; нажатие открывает блок.
func (a *App) showGeoBlocks(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	cfg := a.geoCfg()
	rows := make([][]models.InlineKeyboardButton, 0, len(model.GeoBlocks)+1)
	// Включённые — в порядке показа, за ними остальные.
	blocks := slices.Clone(cfg.Blocks)
	for _, b := range model.GeoBlocks {
		if !cfg.BlockOn(b) {
			blocks = append(blocks, b)
		}
	}
	for _, b := range blocks {
		rows = append(rows, []models.InlineKeyboardButton{btn(geoMark(cfg.BlockOn(b))+geoBlockTitle(lang, b), "gadm:items:"+b)})
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.blocks_title"), append(rows, geoBack(lang, "menu:geo")))
}

// geoPairs раскладывает кнопки: короткие — по две в ряд, длинные — отдельной
// строкой.
func geoPairs(buttons []models.InlineKeyboardButton) [][]models.InlineKeyboardButton {
	var rows [][]models.InlineKeyboardButton
	var short []models.InlineKeyboardButton
	for _, b := range buttons {
		if btnWidth(b) > rowCap(2)*0.85 {
			rows = append(rows, []models.InlineKeyboardButton{b})
			continue
		}
		if short = append(short, b); len(short) == 2 {
			rows, short = append(rows, short), nil
		}
	}
	if len(short) > 0 {
		rows = append(rows, short)
	}
	return rows
}

func geoMark(on bool) string {
	if on {
		return "☑️ "
	}
	return "☐ "
}

// showGeoItems — блок целиком и его строки.
func (a *App) showGeoItems(ctx context.Context, chatID int64, block string) {
	lang := a.lang(chatID)
	cfg := a.geoCfg()
	i := slices.Index(model.GeoBlocks, block)
	if i < 0 {
		a.showGeoBlocks(ctx, chatID)
		return
	}
	toggle := "geoadm.block_off"
	if cfg.BlockOn(block) {
		toggle = "geoadm.block_on"
	}
	rows := [][]models.InlineKeyboardButton{{btn(i18n.T(lang, toggle), "gadm:b:"+block)}}
	items := geoCatalog(lang, a.geoReports(ctx))[i].Items
	// Единственная строка — это и есть блок.
	if len(items) > 1 {
		var buttons []models.InlineKeyboardButton
		for _, it := range items {
			if data := "gadm:i:" + model.GeoItemKey(block, it.ID); len(data) <= cbMaxLen {
				buttons = append(buttons, btn(geoMark(cfg.ItemOn(block, it.ID))+it.Name, data))
			}
		}
		rows = append(append(rows, geoPairs(buttons)...), []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_names"), "gadm:names:"+block)})
	}
	if at := slices.Index(cfg.Blocks, block); at >= 0 && len(cfg.Blocks) > 1 {
		var move []models.InlineKeyboardButton
		if at > 0 {
			move = append(move, btn(i18n.T(lang, "mbt.btn_up"), "gadm:bu:"+block))
		}
		if at+1 < len(cfg.Blocks) {
			move = append(move, btn(i18n.T(lang, "mbt.btn_down"), "gadm:bd:"+block))
		}
		rows = append(rows, move)
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.items_title", html.EscapeString(geoBlockTitle(lang, block))), append(rows, geoBack(lang, "gadm:blocks")))
}

// geoNodeLabel — нода в списках: флаг и имя.
func geoNodeLabel(lang string, n remnawave.Node) string {
	if c := geoCountry(lang, strings.ToLower(n.CountryCode)); c != nil && c.Code != "xx" && !strings.Contains(n.Name, c.Flag) {
		return c.Flag + " " + n.Name
	}
	return n.Name
}

func (a *App) geoNodesOrBack(ctx context.Context, chatID int64) []remnawave.Node {
	topo, err := a.geoTopology(ctx, false)
	if topo == nil || len(topo.nodes) == 0 {
		lang := a.lang(chatID)
		text := i18n.T(lang, "geoadm.empty")
		if e := a.geoNodesErr(err); e != "" {
			text = i18n.T(lang, "geoadm.no_nodes", html.EscapeString(truncRunes(e, geoErrMax)))
		}
		a.sendIfaceKB(ctx, chatID, text, [][]models.InlineKeyboardButton{geoBack(lang, "menu:geo")})
		return nil
	}
	return topo.nodes
}

func (a *App) showGeoNodes(ctx context.Context, chatID int64, page int) {
	lang := a.lang(chatID)
	nodes := a.geoNodesOrBack(ctx, chatID)
	if nodes == nil {
		return
	}
	cfg, reports := a.geoCfg(), a.geoReports(ctx)
	need := geoNeeded(cfg, nodes)
	pages := (len(nodes) + geoNodesPage - 1) / geoNodesPage
	page = max(0, min(page, pages-1))
	var rows [][]models.InlineKeyboardButton
	for _, n := range nodes[page*geoNodesPage : min(len(nodes), (page+1)*geoNodesPage)] {
		mark := "⏳ "
		switch r := reports[n.UUID]; {
		case n.Disabled || !need[n.UUID]:
			mark = "▫️ "
		case r.Error != "":
			mark = "⚠️ "
		case r.CheckedAt != "":
			mark = "✅ "
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(mark+geoNodeLabel(lang, n), "gadm:n:"+n.UUID)})
	}
	if nav := paginationRow("gadm:nodes:", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
		rows = append(rows, nav)
	}
	text := i18n.T(lang, "geoadm.nodes_title")
	if topo, _ := a.geoTopology(ctx, false); topo != nil {
		if hosts := geoUnlinked(cfg, topo); len(hosts) > 0 {
			text += "\n\n" + i18n.T(lang, "geoadm.unlinked", html.EscapeString(geoTitle(hosts, geoTitleNames)))
		}
	}
	a.sendIfaceKB(ctx, chatID, text, append(rows, geoBack(lang, "menu:geo")))
}

func geoFindNode(nodes []remnawave.Node, id string) *remnawave.Node {
	for i := range nodes {
		if nodes[i].UUID == id {
			return &nodes[i]
		}
	}
	return nil
}

// geoExitName — чей результат показывается: слова для настройки exit.
func geoExitName(lang string, nodes []remnawave.Node, exit string) string {
	switch exit {
	case "", model.GeoExitSelf:
		return i18n.T(lang, "geoadm.exit_self")
	case model.GeoExitHide:
		return i18n.T(lang, "geoadm.exit_hide")
	}
	if n := geoFindNode(nodes, exit); n != nil {
		return geoNodeLabel(lang, *n)
	}
	return i18n.T(lang, "geoadm.exit_gone")
}

func (a *App) showGeoNode(ctx context.Context, chatID int64) {
	lang := a.lang(chatID)
	nodes := a.geoNodesOrBack(ctx, chatID)
	if nodes == nil {
		return
	}
	n := geoFindNode(nodes, a.getUI(chatID).geoNode)
	if n == nil {
		a.showGeoNodes(ctx, chatID, 0)
		return
	}
	cfg, r := a.geoCfg(), a.geoReports(ctx)[n.UUID]
	checked := i18n.T(lang, "geoadm.never")
	if r.CheckedAt != "" {
		checked = geoDate(r.CheckedAt)
	}
	text := i18n.T(lang, "geoadm.node_title", html.EscapeString(geoNodeLabel(lang, *n)), checked, html.EscapeString(geoExitName(lang, nodes, cfg.Exits[n.UUID])))
	if r.Error != "" {
		text += i18n.T(lang, "geoadm.node_error", html.EscapeString(r.Error))
	}
	for _, b := range geoFullReport(lang, r) {
		text += "\n\n<b>" + html.EscapeString(b.Title) + "</b>\n" + html.EscapeString(strings.Join(b.Lines, "\n"))
	}
	rows := [][]models.InlineKeyboardButton{{btn(i18n.T(lang, "geoadm.btn_exit"), "gadm:x:0")}}
	// Инбаунды по отдельности — когда их несколько: у моста каждый может
	// выходить через свою ноду.
	if len(n.Inbounds) > 1 {
		for _, ib := range n.Inbounds {
			label := ib.Tag + ": " + i18n.T(lang, "geoadm.exit_node")
			if exit := cfg.Exits[n.UUID+"/"+ib.UUID]; exit != "" {
				label = ib.Tag + ": " + geoExitName(lang, nodes, exit)
			}
			rows = append(rows, []models.InlineKeyboardButton{btn(label, "gadm:ib:"+ib.UUID)})
		}
	}
	a.sendIfaceKB(ctx, chatID, text, append(rows, geoBack(lang, "gadm:nodes:0")))
}

// showGeoExits — выбор, чей результат показывать для ноды или её инбаунда.
func (a *App) showGeoExits(ctx context.Context, chatID int64, page int) {
	lang := a.lang(chatID)
	nodes := a.geoNodesOrBack(ctx, chatID)
	if nodes == nil {
		return
	}
	ui := a.getUI(chatID)
	n := geoFindNode(nodes, ui.geoNode)
	if n == nil {
		a.showGeoNodes(ctx, chatID, 0)
		return
	}
	subject := geoNodeLabel(lang, *n)
	var rows [][]models.InlineKeyboardButton
	if ui.geoInbound != "" {
		i := slices.IndexFunc(n.Inbounds, func(ib remnawave.NodeInbound) bool { return ib.UUID == ui.geoInbound })
		if i < 0 {
			a.showGeoNode(ctx, chatID)
			return
		}
		subject += " · " + n.Inbounds[i].Tag
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.exit_node"), "gadm:set:")})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.exit_self"), "gadm:set:"+model.GeoExitSelf)},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.exit_hide"), "gadm:set:"+model.GeoExitHide)})
	others := slices.DeleteFunc(slices.Clone(nodes), func(x remnawave.Node) bool { return x.UUID == n.UUID })
	if len(others) > 0 {
		pages := (len(others) + geoNodesPage - 1) / geoNodesPage
		page = max(0, min(page, pages-1))
		for _, x := range others[page*geoNodesPage : min(len(others), (page+1)*geoNodesPage)] {
			rows = append(rows, []models.InlineKeyboardButton{btn(geoNodeLabel(lang, x), "gadm:set:"+x.UUID)})
		}
		if nav := paginationRow("gadm:x:", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
			rows = append(rows, nav)
		}
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.exit_title", html.EscapeString(subject)), append(rows, geoBack(lang, "gadm:n:"+n.UUID)))
}

func (a *App) setGeoExit(ctx context.Context, chatID int64, exit string) {
	nodes := a.geoNodesOrBack(ctx, chatID)
	if nodes == nil {
		return
	}
	ui := a.getUI(chatID)
	key := ui.geoNode
	if ui.geoInbound != "" {
		key += "/" + ui.geoInbound
	}
	err := a.editGeo(ctx, func(g *model.GeoCheckConfig) error {
		exits := cloneGeoCfg(*g).Exits
		if exit == "" {
			delete(exits, key)
		} else {
			exits[key] = exit
		}
		clean, err := geoCleanExits(exits, g.Exits, nodes)
		g.Exits = clean
		return err
	})
	a.interfaceConfigSaved(ctx, chatID, err)
	if err == nil {
		ui.geoInbound = ""
		a.showGeoNode(ctx, chatID)
	}
}

// geoInput — ответ на вопрос о периоде или названии. false — ввод не отсюда.
func (a *App) geoInput(ctx context.Context, chatID int64, ui *uiState, text string) bool {
	if ui.adminInput == "geo_name" {
		a.setGeoName(ctx, chatID, ui, text)
		return true
	}
	if ui.adminInput != "geo_days" {
		return false
	}
	lang := a.lang(chatID)
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 1 || n > model.GeoMaxDays {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.askInput(ctx, chatID, i18n.T(lang, "geoadm.ask_days", model.GeoMaxDays), "menu:geo")
		return true
	}
	ui.adminInput = ""
	a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { g.Days = n }, func() { a.showGeoAdmin(ctx, chatID) })
	return true
}
