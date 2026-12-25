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

// «Геочек → 🎨 Вид для пользователя»: виды раздела, сервисы, кнопка, названия.

func geoGroupName(lang, group string) string {
	if group == model.GeoGroupState {
		return i18n.T(lang, "geoadm.group_state")
	}
	return i18n.T(lang, "geoadm.group_country")
}

func geoModeName(lang, mode string) string {
	if mode == model.GeoModeServers {
		return i18n.T(lang, "geoadm.mode_servers")
	}
	return i18n.T(lang, "geoadm.mode_services")
}

func (a *App) showGeoLook(ctx context.Context, chatID int64) {
	lang, cfg := a.lang(chatID), a.geoCfg()
	v := cfg.View
	var modes []models.InlineKeyboardButton
	for _, m := range model.GeoModes {
		modes = append(modes, btn(geoMark(slices.Contains(v.Modes, m))+geoModeName(lang, m), "gadm:mode:"+m))
	}
	rows := [][]models.InlineKeyboardButton{modes}
	if len(v.Modes) > 1 {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_first", geoModeName(lang, v.Modes[0])), "gadm:first")})
	}
	rows = append(rows,
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_group", geoGroupName(lang, v.Group)), "gadm:group")},
		[]models.InlineKeyboardButton{btn(geoMark(!v.HideNo)+i18n.T(lang, "geoadm.btn_no"), "gadm:hide:no")},
		[]models.InlineKeyboardButton{btn(geoMark(!v.HideUnknown)+i18n.T(lang, "geoadm.btn_unknown"), "gadm:hide:unknown")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_cols", v.Columns), "gadm:cols")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_services"), "gadm:svcs:0"), btn(i18n.T(lang, "geoadm.btn_blocks_short"), "gadm:blocks")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_sets"), "gadm:sets"), btn(i18n.T(lang, "geoadm.btn_hints"), "gadm:hints")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_button"), "gadm:btn")},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_texts"), "tx:geo:0")},
		geoBack(lang, "menu:geo"))
	text := i18n.T(lang, "geoadm.look_title")
	if len(cfg.ShownModes()) < len(v.Modes) {
		text += "\n\n" + i18n.T(lang, "geoadm.look_no_blocks")
	}
	a.sendIfaceKB(ctx, chatID, text, rows)
}

// onGeoLook — действия раздела «Вид для пользователя».
func (a *App) onGeoLook(ctx context.Context, chatID int64, action, arg string) {
	ui := a.getUI(chatID)
	look := func(edit func(v *model.GeoView)) {
		a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { edit(&g.View) }, func() { a.showGeoLook(ctx, chatID) })
	}
	switch action {
	case "look":
		a.showGeoLook(ctx, chatID)
	case "mode":
		if slices.Contains(model.GeoModes, arg) {
			look(func(v *model.GeoView) {
				// Без единого вида раздела нет — для этого есть «Раздел выключен».
				if next := geoFlip(v.Modes, arg); len(next) > 0 {
					v.Modes = next
				}
			})
		}
	case "first":
		look(func(v *model.GeoView) { slices.Reverse(v.Modes) })
	case "group":
		look(func(v *model.GeoView) {
			if v.Group == model.GeoGroupState {
				v.Group = model.GeoGroupCountry
			} else {
				v.Group = model.GeoGroupState
			}
		})
	case "cols":
		look(func(v *model.GeoView) { v.Columns = v.Columns%model.GeoMaxColumns + 1 })
	case "hide":
		show := a.showGeoHints
		if arg == "no" || arg == "unknown" {
			show = a.showGeoLook
		}
		a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) {
			if off := geoHideFlag(&g.View, arg); off != nil {
				*off = !*off
			}
		}, func() { show(ctx, chatID) })
	case "hints":
		a.showGeoHints(ctx, chatID)
	case "sets":
		a.showGeoSets(ctx, chatID)
	case "st":
		a.showGeoSet(ctx, chatID, arg)
	case "stt":
		id, service, _ := strings.Cut(arg, ":")
		a.editGeoSet(ctx, chatID, id, func(s *model.GeoSet) { s.Services = geoFlip(s.Services, service) })
	case "sta":
		a.askGeoName(ctx, chatID, "newset:", "gadm:sets")
	case "stn":
		a.askGeoName(ctx, chatID, "set:"+arg, "gadm:st:"+arg)
	case "stx":
		a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) {
			g.View.Sets = slices.DeleteFunc(g.View.Sets, func(s model.GeoSet) bool { return s.ID == arg })
		}, func() { a.showGeoSets(ctx, chatID) })
	case "strst":
		a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { g.View.Sets = model.GeoDefaultSets() }, func() { a.showGeoSets(ctx, chatID) })
	case "svcs":
		page, _ := strconv.Atoi(arg)
		a.showGeoServiceList(ctx, chatID, page)
	case "sv":
		a.showGeoServiceCard(ctx, chatID, arg)
	case "svh", "svt", "svu", "svd":
		a.editGeoServices(ctx, chatID, arg, func(list []model.GeoServiceView, i int) {
			switch action {
			case "svh":
				list[i].Hidden = !list[i].Hidden
			case "svt":
				s := list[i]
				copy(list[1:i+1], list[:i])
				list[0] = s
			case "svu":
				geoSwap(list, i, -1)
			case "svd":
				geoSwap(list, i, 1)
			}
		})
	case "svr":
		a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { g.View.Services = nil }, func() { a.showGeoServiceList(ctx, chatID, 0) })
	case "svn":
		a.askGeoName(ctx, chatID, "service:"+arg, "gadm:sv:"+arg)
	case "names":
		a.showGeoNames(ctx, chatID, arg)
	case "in":
		block, _, _ := strings.Cut(arg, ":")
		a.askGeoName(ctx, chatID, "item:"+arg, "gadm:names:"+block)
	case "bu", "bd":
		a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) {
			delta := 1
			if action == "bu" {
				delta = -1
			}
			geoSwap(g.Blocks, slices.Index(g.Blocks, arg), delta)
		}, func() { a.showGeoItems(ctx, chatID, arg) })
	case "btn":
		a.showGeoButton(ctx, chatID)
	case "style":
		a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { g.View.ButtonStyle = nextStyle(g.View.ButtonStyle) }, func() { a.showGeoButton(ctx, chatID) })
	case "icon":
		ui.adminInput = "geo_icon"
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "geoadm.ask_icon"), "gadm:btn")
	}
}

// geoHideFlag — выключатель вида по его имени в кнопке; nil — такого нет.
func geoHideFlag(v *model.GeoView, what string) *bool {
	switch what {
	case "no":
		return &v.HideNo
	case "unknown":
		return &v.HideUnknown
	case "advice":
		return &v.HideAdvice
	case "plans":
		return &v.HidePlans
	case "watch":
		return &v.HideWatch
	case "table":
		return &v.HideTable
	}
	return nil
}

func geoSwap[T any](list []T, i, delta int) {
	if j := i + delta; i >= 0 && j >= 0 && j < len(list) {
		list[i], list[j] = list[j], list[i]
	}
}

// geoServiceViews — настройки всех сервисов в порядке показа; сервис, которого
// сейчас нет в отчётах, остаётся в конце.
func geoServiceViews(cfg model.GeoCheckConfig, catalog []model.AdminGeoItem) []model.GeoServiceView {
	out := make([]model.GeoServiceView, 0, len(catalog))
	known := map[string]bool{}
	for _, it := range catalog {
		known[it.ID] = true
		out = append(out, geoServiceView(cfg, it.ID))
	}
	for _, s := range cfg.View.Services {
		if !known[s.ID] {
			out = append(out, s)
		}
	}
	return out
}

func (a *App) showGeoServiceList(ctx context.Context, chatID int64, page int) {
	lang, cfg := a.lang(chatID), a.geoCfg()
	list := geoServiceCatalog(lang, cfg, a.geoReports(ctx))
	pages := (len(list) + geoNodesPage - 1) / geoNodesPage
	page = max(0, min(page, pages-1))
	var rows [][]models.InlineKeyboardButton
	for i := page * geoNodesPage; i < min(len(list), (page+1)*geoNodesPage); i++ {
		v, data := geoServiceView(cfg, list[i].ID), "gadm:svn:"+list[i].ID
		if len(data) > cbMaxLen {
			continue
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(geoMark(!v.Hidden)+strconv.Itoa(i+1)+". "+geoServiceTitle(cfg, list[i]), "gadm:sv:"+list[i].ID)})
	}
	if nav := paginationRow("gadm:svcs:", page, pages, i18n.T(lang, "btn.prev"), i18n.T(lang, "btn.next")); len(nav) > 0 {
		rows = append(rows, nav)
	}
	if len(cfg.View.Services) > 0 {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_svc_reset"), "gadm:svr")})
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.services_title"), append(rows, geoBack(lang, "gadm:look")))
}

func (a *App) showGeoServiceCard(ctx context.Context, chatID int64, id string) {
	lang, cfg := a.lang(chatID), a.geoCfg()
	list := geoServiceCatalog(lang, cfg, a.geoReports(ctx))
	i := slices.IndexFunc(list, func(it model.AdminGeoItem) bool { return it.ID == id })
	if i < 0 {
		a.showGeoServiceList(ctx, chatID, 0)
		return
	}
	toggle := "geoadm.svc_on"
	if geoServiceView(cfg, id).Hidden {
		toggle = "geoadm.svc_off"
	}
	rows := [][]models.InlineKeyboardButton{
		{btn(i18n.T(lang, toggle), "gadm:svh:"+id)},
		{btn(i18n.T(lang, "geoadm.btn_name"), "gadm:svn:"+id)},
	}
	var move []models.InlineKeyboardButton
	if i > 0 {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_top"), "gadm:svt:"+id)})
		move = append(move, btn(i18n.T(lang, "mbt.btn_up"), "gadm:svu:"+id))
	}
	if i+1 < len(list) {
		move = append(move, btn(i18n.T(lang, "mbt.btn_down"), "gadm:svd:"+id))
	}
	rows = append(rows, move, geoBack(lang, "gadm:svcs:"+strconv.Itoa(i/geoNodesPage)))
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.service_title", html.EscapeString(geoServiceTitle(cfg, list[i])), i+1, len(list), html.EscapeString(list[i].Name)), rows)
}

// editGeoServices правит список сервисов: change получает его целиком и место
// сервиса id. Правка идёт под замком конфига, поэтому каталог и язык читаются
// до неё.
func (a *App) editGeoServices(ctx context.Context, chatID int64, id string, change func(list []model.GeoServiceView, i int)) {
	lang, reports := a.lang(chatID), a.geoReports(ctx)
	a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) {
		list := geoServiceViews(*g, geoServiceCatalog(lang, *g, reports))
		if i := slices.IndexFunc(list, func(s model.GeoServiceView) bool { return s.ID == id }); i >= 0 {
			change(list, i)
			g.View.Services = list
		}
	}, func() { a.showGeoServiceCard(ctx, chatID, id) })
}

// showGeoNames — свои названия строк блока.
func (a *App) showGeoNames(ctx context.Context, chatID int64, block string) {
	lang, cfg := a.lang(chatID), a.geoCfg()
	i := slices.Index(model.GeoBlocks, block)
	if i < 0 {
		a.showGeoBlocks(ctx, chatID)
		return
	}
	var rows [][]models.InlineKeyboardButton
	for _, it := range geoCatalog(lang, a.geoReports(ctx))[i].Items {
		key := model.GeoItemKey(block, it.ID)
		if len("gadm:in:"+key) > cbMaxLen {
			continue
		}
		label := it.Name
		if own := cfg.View.Names[key]; own != "" {
			label = "✏️ " + own
		}
		rows = append(rows, []models.InlineKeyboardButton{btn(label, "gadm:in:"+key)})
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.names_title", html.EscapeString(geoBlockTitle(lang, block))), append(rows, geoBack(lang, "gadm:items:"+block)))
}

func (a *App) askGeoName(ctx context.Context, chatID int64, target, back string) {
	ui := a.getUI(chatID)
	ui.adminInput, ui.geoName = "geo_name", target
	a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "geoadm.ask_name", model.GeoNameMax), back)
}

// setGeoName — ответ на вопрос о названии сервиса или строки; «-» возвращает
// стандартное.
func (a *App) setGeoName(ctx context.Context, chatID int64, ui *uiState, text string) {
	kind, id, _ := strings.Cut(ui.geoName, ":")
	name := strings.Join(strings.Fields(text), " ")
	if name == "-" || name == "—" {
		name = ""
	} else if !model.GeoNameValid(name) {
		setTelegramAuditStatus(ctx, telegramAuditFailed)
		a.askInput(ctx, chatID, i18n.T(a.lang(chatID), "geoadm.ask_name", model.GeoNameMax), ui.inputBack)
		return
	}
	ui.adminInput, ui.geoName = "", ""
	switch kind {
	case "newset":
		a.addGeoSet(ctx, chatID, name)
		return
	case "set":
		a.editGeoSet(ctx, chatID, id, func(s *model.GeoSet) { s.Name = name })
		return
	case "service":
		a.editGeoServices(ctx, chatID, id, func(list []model.GeoServiceView, i int) { list[i].Name = name })
		return
	}
	block, _, _ := strings.Cut(id, ":")
	a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) {
		names := cloneGeoCfg(*g).View.Names
		if names == nil {
			names = map[string]string{}
		}
		names[id] = name
		if name == "" {
			delete(names, id)
		}
		g.View.Names = names
	}, func() { a.showGeoNames(ctx, chatID, block) })
}

func (a *App) showGeoButton(ctx context.Context, chatID int64) {
	lang, bl := a.lang(chatID), a.botLang()
	a.getUI(chatID).txtBack = "gadm:btn"
	b := a.geoButton(bl)
	icon := i18n.T(lang, "mbt.icon_none")
	switch view := a.geoCfg().View; {
	case view.ButtonIcon != "" && a.iconsOff.Load():
		icon = i18n.T(lang, "mbt.icon_off")
	case view.ButtonIcon != "":
		icon = i18n.T(lang, "mbt.icon_set")
	}
	styleIcon, style, _ := strings.Cut(menuStyleLabel(lang, b.Style), " ")
	b.CallbackData = "gadm:btn"
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.button_title", html.EscapeString(i18n.T(bl, "btn.geocheck")), icon), [][]models.InlineKeyboardButton{
		{b},
		{btn(i18n.T(lang, "geoadm.btn_label"), "tx:k:btn.geocheck")},
		{btn(i18n.T(lang, "mbt.btn_icon"), "gadm:icon"), btn(i18n.T(lang, "mbt.btn_style", styleIcon, style), "gadm:style")},
		geoBack(lang, "gadm:look"),
	})
}

// setGeoIcon — ответ на вопрос об иконке кнопки: премиум-эмодзи из сообщения
// или «-», чтобы убрать.
func (a *App) setGeoIcon(ctx context.Context, chatID int64, m *models.Message) {
	lang, ui := a.lang(chatID), a.getUI(chatID)
	icon, clear := customEmojiID(m)
	if !clear {
		problem := ""
		if icon == "" {
			problem = "mbt.bad_icon"
		} else if !a.probeGeoIcon(ctx, chatID, icon) {
			problem = "mbt.icon_rejected"
		}
		if problem != "" {
			setTelegramAuditStatus(ctx, telegramAuditFailed)
			a.askInput(ctx, chatID, i18n.T(lang, problem)+"\n\n"+i18n.T(lang, "geoadm.ask_icon"), ui.inputBack)
			return
		}
	}
	ui.adminInput = ""
	a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) { g.View.ButtonIcon = icon }, func() { a.showGeoButton(ctx, chatID) })
}

// geoTextKeys — тексты раздела, которые правит админ.
func geoTextKeys() []string {
	var keys []string
	for _, e := range i18n.EditableAll() {
		if e.Key == "btn.geocheck" || strings.HasPrefix(e.Key, "geo.") {
			keys = append(keys, e.Key)
		}
	}
	return keys
}

// AdminWebGeoTexts — те же тексты для веб-админки.
func (a *App) AdminWebGeoTexts(page int) ([]model.AdminWebTextItem, int, string) {
	return a.adminTextItems(geoTextKeys(), page)
}

// showGeoTexts — тексты раздела в редакторе текстов.
func (a *App) showGeoTexts(ctx context.Context, chatID int64, page int) {
	keys := geoTextKeys()
	lang := a.lang(chatID)
	a.showTextsList(ctx, chatID, i18n.T(lang, "tx.list_title", i18n.T(lang, "btn.geo_admin"), len(keys)), keys, page, "tx:geo:", "gadm:look")
}
