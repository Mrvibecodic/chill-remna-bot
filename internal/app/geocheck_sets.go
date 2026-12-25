package app

import (
	"context"
	"html"
	"slices"
	"strconv"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

// «Вид для пользователя → 🎯 Подборки» и «💡 Подсказки».

// showGeoHints — советы, строка у тарифов, таблица и уведомления.
func (a *App) showGeoHints(ctx context.Context, chatID int64) {
	lang, v := a.lang(chatID), a.geoCfg().View
	row := func(on bool, key, what string) []models.InlineKeyboardButton {
		return []models.InlineKeyboardButton{btn(geoMark(on)+i18n.T(lang, key), "gadm:hide:"+what)}
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.hints_title"), [][]models.InlineKeyboardButton{
		row(!v.HideAdvice, "geoadm.btn_advice", "advice"),
		row(!v.HidePlans, "geoadm.btn_plans", "plans"),
		row(!v.HideWatch, "geoadm.btn_watch", "watch"),
		row(!v.HideTable, "geoadm.btn_table", "table"),
		geoBack(lang, "gadm:look"),
	})
}

func (a *App) showGeoSets(ctx context.Context, chatID int64) {
	lang, sets := a.lang(chatID), a.geoCfg().View.Sets
	var rows [][]models.InlineKeyboardButton
	for _, s := range sets {
		rows = append(rows, []models.InlineKeyboardButton{btn(geoSetTitle(lang, s)+" · "+strconv.Itoa(len(s.Services)), "gadm:st:"+s.ID)})
	}
	if len(sets) < model.GeoMaxSets {
		rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_set_add"), "gadm:sta")})
	}
	rows = append(rows, []models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_sets_reset"), "gadm:strst")}, geoBack(lang, "gadm:look"))
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.sets_title"), rows)
}

func (a *App) showGeoSet(ctx context.Context, chatID int64, id string) {
	lang, cfg, reports := a.lang(chatID), a.geoCfg(), a.geoReports(ctx)
	at := geoSetAt(cfg.View.Sets, id)
	if at < 0 {
		a.showGeoSets(ctx, chatID)
		return
	}
	set, checkable := cfg.View.Sets[at], geoCheckable(lang, cfg, reports)
	var buttons []models.InlineKeyboardButton
	for _, it := range geoServiceCatalog(lang, cfg, reports) {
		if data := "gadm:stt:" + id + ":" + it.ID; len(data) <= cbMaxLen && slices.Contains(checkable, it.ID) {
			buttons = append(buttons, btn(geoMark(slices.Contains(set.Services, it.ID))+geoServiceTitle(cfg, it), data))
		}
	}
	a.sendIfaceKB(ctx, chatID, i18n.T(lang, "geoadm.set_title", html.EscapeString(geoSetTitle(lang, set))), append(geoPairs(buttons),
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_name"), "gadm:stn:"+id)},
		[]models.InlineKeyboardButton{btn(i18n.T(lang, "geoadm.btn_set_del"), "gadm:stx:"+id)},
		geoBack(lang, "gadm:sets")))
}

func geoSetAt(sets []model.GeoSet, id string) int {
	return slices.IndexFunc(sets, func(s model.GeoSet) bool { return s.ID == id })
}

// editGeoSet правит подборку id и показывает её.
func (a *App) editGeoSet(ctx context.Context, chatID int64, id string, edit func(*model.GeoSet)) {
	a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) {
		if i := geoSetAt(g.View.Sets, id); i >= 0 {
			edit(&g.View.Sets[i])
		}
	}, func() { a.showGeoSet(ctx, chatID, id) })
}

func (a *App) addGeoSet(ctx context.Context, chatID int64, name string) {
	id := ""
	a.geoEdited(ctx, chatID, func(g *model.GeoCheckConfig) {
		for n := 1; id == "" || geoSetAt(g.View.Sets, id) >= 0; n++ {
			id = "s" + strconv.Itoa(n)
		}
		g.View.Sets = append(g.View.Sets, model.GeoSet{ID: id, Name: name, Services: []string{}})
	}, func() { a.showGeoSet(ctx, chatID, id) })
}
