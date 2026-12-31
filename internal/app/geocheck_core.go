package app

import (
	"context"
	"errors"
	"html"
	"maps"
	"slices"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

// Общее для настроек геочека в боте и в веб-админке.

var errGeoInvalid = errors.New("invalid geocheck settings")

// geoKnownItems — строки, которые присылает geocheck 0.3.0. Новые проверки
// следующих версий добавляются к списку сами, из отчётов нод.
var geoKnownItems = map[string][]model.GeoItem{
	model.GeoBlockCountry: {{ID: "consensus"}},
	model.GeoBlockAI: {
		{ID: "chatgpt_web", Name: "ChatGPT (web)"}, {ID: "chatgpt_app", Name: "ChatGPT (app)"}, {ID: "claude_access", Name: "Claude"},
		{ID: "gemini_access", Name: "Gemini"}, {ID: "notebooklm_access", Name: "NotebookLM"}, {ID: "api_deepseek", Name: "DeepSeek API"},
		{ID: "api_openai", Name: "OpenAI API"}, {ID: "api_anthropic", Name: "Anthropic API"}, {ID: "api_gemini", Name: "Google Gemini API"},
		{ID: "api_qwen_intl", Name: "Qwen (Singapore) API"}, {ID: "api_qwen_cn", Name: "Qwen (Beijing) API"},
		{ID: "api_moonshot", Name: "Kimi / Moonshot API"}, {ID: "api_zhipu", Name: "Zhipu GLM API"},
	},
	model.GeoBlockAccess: {
		{ID: "youtube_premium_access", Name: "YouTube Premium"}, {ID: "netflix_access", Name: "Netflix"}, {ID: "tiktok_access", Name: "TikTok"},
		{ID: "youtube_music", Name: "YouTube Music"}, {ID: "google_captcha"}, {ID: "spotify_signup"}, {ID: "reddit_guest"},
	},
	model.GeoBlockServices: {
		{ID: "google", Name: "Google"}, {ID: "youtube", Name: "YouTube"}, {ID: "twitch", Name: "Twitch"}, {ID: "chatgpt", Name: "ChatGPT"},
		{ID: "netflix", Name: "Netflix"}, {ID: "spotify", Name: "Spotify"}, {ID: "deezer", Name: "Deezer"}, {ID: "reddit", Name: "Reddit"},
		{ID: "prime", Name: "Amazon Prime Video"}, {ID: "apple", Name: "Apple"}, {ID: "steam", Name: "Steam"}, {ID: "playstation", Name: "PlayStation"},
		{ID: "tiktok", Name: "TikTok"}, {ID: "ookla", Name: "Ookla Speedtest"}, {ID: "jetbrains", Name: "JetBrains"}, {ID: "bing", Name: "Microsoft (Bing)"},
	},
	model.GeoBlockReputation: {{ID: "type"}, {ID: "risk"}, {ID: "flags"}},
}

// geoCatalog — блоки и строки для выбора: известные и встреченные в отчётах.
func geoCatalog(lang string, reports map[string]model.GeoReport) []model.AdminGeoBlock {
	out := make([]model.AdminGeoBlock, 0, len(model.GeoBlocks))
	for _, block := range model.GeoBlocks {
		b := model.AdminGeoBlock{ID: block, Title: geoBlockTitle(lang, block), Items: []model.AdminGeoItem{}}
		seen := map[string]bool{}
		add := func(it model.GeoItem) {
			if !seen[it.ID] {
				seen[it.ID] = true
				b.Items = append(b.Items, model.AdminGeoItem{ID: it.ID, Name: geoItemName(lang, block, it)})
			}
		}
		for _, it := range geoKnownItems[block] {
			add(it)
		}
		var found []model.GeoItem
		for _, r := range reports {
			found = append(found, r.Blocks[block]...)
		}
		// Отчёты лежат в карте: без сортировки порядок менялся бы от показа к показу.
		slices.SortFunc(found, func(x, y model.GeoItem) int { return strings.Compare(x.ID, y.ID) })
		for _, it := range found {
			add(it)
		}
		out = append(out, b)
	}
	return out
}

// geoReportRows — отчёт ноды готовыми строками, как в сообщении бота.
func geoReportRows(lang string, cfg model.GeoCheckConfig, r model.GeoReport) []model.AdminGeoRow {
	out := []model.AdminGeoRow{}
	for _, b := range geoBlocks(lang, cfg, r) {
		row := model.AdminGeoRow{Title: b.Title}
		for _, x := range b.Rows {
			row.Lines = append(row.Lines, html.UnescapeString(stripHTMLTags(geoLine(lang, b.ID, x))))
		}
		out = append(out, row)
	}
	return out
}

// geoFullReport — весь отчёт ноды, без настроек показа: по нему админ решает,
// что показывать.
func geoFullReport(lang string, r model.GeoReport) []model.AdminGeoRow {
	return geoReportRows(lang, model.GeoCheckConfig{Blocks: model.GeoBlocks}, r)
}

// AdminWebGeoReport — окно отчёта ноды: полный отчёт и вид пользователя.
func (a *App) AdminWebGeoReport(ctx context.Context, node string) (model.AdminGeoReport, error) {
	r, ok := a.geoReports(ctx)[node]
	if !ok || r.CheckedAt == "" {
		return model.AdminGeoReport{}, model.ErrGeoNoReport
	}
	st, ok := a.geoStore()
	if !ok {
		return model.AdminGeoReport{}, errStorageUnavailable
	}
	detail, err := st.GeoReportDetail(ctx, node)
	if err != nil {
		return model.AdminGeoReport{}, err
	}
	cfg := a.geoCfg()
	out := model.AdminGeoReport{CheckedAt: r.CheckedAt, Hosts: []string{}, Detail: detail,
		User: geoReportRows(i18n.ContextLanguage(ctx, a.botLang()), cfg, r)}
	if topo, _ := a.geoTopology(ctx, false); topo != nil {
		for _, h := range topo.hosts {
			name := geoHostName(h)
			if name == "" || slices.Contains(out.Hosts, name) {
				continue
			}
			if exits, _ := geoHostExits(cfg, topo, h); slices.Contains(exits, node) {
				out.Hosts = append(out.Hosts, name)
			}
		}
	}
	return out, nil
}

// editGeo меняет настройки на копии конфига; в памяти они появляются только
// после записи в базу. Если изменилось то, от чего зависит, какие ноды и когда
// проверять, проход геочека начинается сразу.
func (a *App) editGeo(ctx context.Context, edit func(*model.GeoCheckConfig) error) error {
	was := a.geoCfg()
	if err := a.editGeoLocked(ctx, edit); err != nil {
		return err
	}
	if now := a.geoCfg(); now.Enabled && (!was.Enabled || was.Days != now.Days || !maps.Equal(was.Exits, now.Exits)) {
		a.geoWake()
	}
	return nil
}

func (a *App) editGeoLocked(ctx context.Context, edit func(*model.GeoCheckConfig) error) error {
	a.cfgSaveMu.Lock()
	defer a.cfgSaveMu.Unlock()
	if a.restoring.Load() {
		return errRestoring
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.botCfg == nil || a.store == nil {
		return errStorageUnavailable
	}
	cfg, err := a.botCfg.Clone()
	if err != nil {
		return err
	}
	cfg.NormalizeGeoCheck()
	if err := edit(&cfg.GeoCheck); err != nil {
		return err
	}
	if !cfg.GeoCheck.Valid() {
		return errGeoInvalid
	}
	cfg.GeoCheck.Init = true
	if err := a.store.SaveConfig(ctx, cfg); err != nil {
		return err
	}
	a.botCfg.GeoCheck = cfg.GeoCheck
	return nil
}

// geoCleanExits убирает из настроек выхода лишнее: удалённые ноды и «сама
// нода» там, где это и так по умолчанию. Инбаунд, выключенный на ноде,
// остаётся: его могут включить снова. Выход через неизвестную ноду — отказ,
// кроме уже сохранённого (cur): ноду удалили в панели, и это не повод не
// сохранять остальное.
func geoCleanExits(exits, cur map[string]string, nodes []remnawave.Node) (map[string]string, error) {
	known := map[string]bool{}
	for _, n := range nodes {
		known[n.UUID] = true
	}
	out := map[string]string{}
	for key, exit := range exits {
		node, _, inbound := strings.Cut(key, "/")
		if !known[node] {
			continue
		}
		if exit == node {
			exit = model.GeoExitSelf
		}
		if exit != model.GeoExitSelf && exit != model.GeoExitHide && !known[exit] && cur[key] != exit {
			return nil, errGeoInvalid
		}
		// У ноды «сама» — умолчание; у инбаунда — только если нода не
		// отправлена на другой выход.
		if exit == model.GeoExitSelf && (!inbound || exits[node] == "" || exits[node] == model.GeoExitSelf || exits[node] == node) {
			continue
		}
		out[key] = exit
	}
	return out, nil
}

func (a *App) AdminWebGeoCheck(ctx context.Context) model.AdminWebGeoCheck {
	lang := i18n.ContextLanguage(ctx, a.botLang())
	reports := a.geoReports(ctx)
	out := model.AdminWebGeoCheck{GeoCheckConfig: a.geoCfg(), Catalog: geoCatalog(lang, reports), Nodes: []model.AdminGeoNode{}}
	out.Services = geoServiceCatalog(lang, out.GeoCheckConfig, reports)
	out.Sources, out.Hosts, out.Countries = []model.AdminGeoSource{}, []model.AdminGeoItem{}, geoSeenCountries(lang, reports)
	for _, s := range geoSources(lang, out.GeoCheckConfig, reports) {
		out.Sources = append(out.Sources, model.AdminGeoSource{AdminGeoItem: model.AdminGeoItem{ID: s.id, Name: s.title}, Base: s.base, Checks: s.checks})
	}
	out.SetNames, out.StandardScreens = map[string]string{}, model.GeoDefaultScreens()
	for _, s := range model.GeoDefaultSets() {
		out.SetNames[s.ID] = geoSetTitle(lang, s)
	}
	for i, s := range out.StandardScreens {
		out.StandardScreens[i].Name = geoScreenTitle(lang, s)
	}
	out.Running, out.Done, out.Total = a.geoProgress()
	topo, err := a.geoTopology(ctx, false)
	out.NodesError, out.Unlinked = a.geoNodesErr(err), []string{}
	if topo == nil {
		return out
	}
	out.Unlinked = geoUnlinked(out.GeoCheckConfig, topo)
	out.Hosts = geoHostItems(topo)
	need := geoNeeded(out.GeoCheckConfig, topo.nodes)
	for _, n := range topo.nodes {
		r := reports[n.UUID]
		node := model.AdminGeoNode{ID: n.UUID, Name: n.Name, Disabled: n.Disabled, Connected: n.Connected, Needed: need[n.UUID],
			Inbounds: []model.AdminGeoInbound{}, CheckedAt: r.CheckedAt, Error: r.Error}
		if c := geoCountry(lang, strings.ToLower(n.CountryCode)); c != nil && c.Code != "xx" {
			node.Flag = c.Flag
		}
		for _, ib := range n.Inbounds {
			node.Inbounds = append(node.Inbounds, model.AdminGeoInbound{ID: ib.UUID, Name: ib.Tag})
		}
		out.Nodes = append(out.Nodes, node)
	}
	return out
}

// AdminWebSetGeoCheck сохраняет раздел целиком. Список нод берётся из панели:
// без него выходы проверить нечем, и они остаются прежними.
func (a *App) AdminWebSetGeoCheck(ctx context.Context, g model.GeoCheckConfig) error {
	topo, _ := a.geoTopology(ctx, false)
	if icon := g.View.ButtonIcon; icon != "" && icon != a.geoCfg().View.ButtonIcon && (a.cfg == nil || !a.probeGeoIcon(ctx, a.cfg.AdminID, icon)) {
		return model.ErrGeoIconRejected
	}
	return a.editGeo(ctx, func(cur *model.GeoCheckConfig) error {
		if topo == nil {
			g.Exits = cur.Exits
		} else {
			exits, err := geoCleanExits(g.Exits, cur.Exits, topo.nodes)
			if err != nil {
				return err
			}
			g.Exits = exits
		}
		*cur = g
		return nil
	})
}

// AdminWebRunGeoCheck — «Проверить сейчас».
func (a *App) AdminWebRunGeoCheck(context.Context) error {
	if a.panelClient() == nil {
		return errors.New("panel unavailable")
	}
	a.geoCheckNow()
	return nil
}
