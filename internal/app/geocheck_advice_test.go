package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

const (
	gYes, gPart, gNo, gUnk = model.GeoStateYes, model.GeoStatePartial, model.GeoStateNo, model.GeoStateUnknown
)

// geoExit — выход с заданными ответами проверок: «блок:строка» → состояние.
func geoExit(id, name string, risk int, states map[string]string) geoServer {
	r := model.GeoReport{NodeUUID: id, CheckedAt: "2026-12-24T10:00:00Z", Blocks: map[string][]model.GeoItem{
		model.GeoBlockReputation: {{ID: "risk", Percent: risk}}}}
	for key, state := range states {
		block, item, _ := strings.Cut(key, ":")
		r.Blocks[block] = append(r.Blocks[block], model.GeoItem{ID: item, State: state})
	}
	return geoServer{exit: id, names: []string{name}, report: r}
}

func geoReportsOf(servers []geoServer) map[string]model.GeoReport {
	out := map[string]model.GeoReport{}
	for _, s := range servers {
		out[s.exit] = s.report
	}
	return out
}

func geoBoardOf(cfg model.GeoCheckConfig, servers []geoServer) geoBoard {
	return newGeoBoard("ru", cfg, geoReportsOf(servers), servers)
}

func TestGeoAdvice(t *testing.T) {
	n := func(name, state string, risk int, off bool) geoNamed {
		return geoNamed{name: name, state: state, note: "вход", risk: risk, off: off}
	}
	for title, tc := range map[string]struct {
		in   []geoNamed
		want string
	}{
		"один сервер":             {[]geoNamed{n("A", gYes, 0, false)}, ""},
		"работает раньше части":   {[]geoNamed{n("A", gPart, 0, false), n("<B>", gYes, 2, false)}, "👉 Включите: <b>&lt;B&gt;</b>"},
		"меньше риск":             {[]geoNamed{n("X", gNo, 0, false), n("A", gYes, 1, false), n("B", gYes, 0, false)}, "👉 Включите: <b>B</b>"},
		"равные — по порядку":     {[]geoNamed{n("X", gNo, 0, false), n("A", gYes, 0, false), n("B", gYes, 0, false)}, "👉 Включите: <b>A</b>"},
		"не на связи не советуем": {[]geoNamed{n("A", gYes, 0, true), n("B", gYes, 2, false)}, "👉 Включите: <b>B</b>"},
		"только с ограничениями":  {[]geoNamed{n("A", gNo, 0, false), n("B", gPart, 0, false)}, "👉 Лучше других: <b>B</b> — вход"},
		"везде":               {[]geoNamed{n("A", gYes, 0, false), n("B", gYes, 2, false)}, "👍 Подойдёт любой ваш сервер"},
		"нигде":               {[]geoNamed{n("A", gNo, 0, false), n("B", gNo, 0, false)}, "😔 Сейчас не работает ни на одном вашем сервере"},
		"не всё известно":     {[]geoNamed{n("A", gNo, 0, false), n("B", gUnk, 0, false)}, ""},
		"рабочий не на связи": {[]geoNamed{n("A", gNo, 0, false), n("B", gYes, 0, true)}, ""},
	} {
		if got := geoBoardOf(geoTestCfg(), nil).advice(tc.in); got != tc.want {
			t.Errorf("%s: %q", title, got)
		}
	}
}

// У хоста два выхода с разными ответами: счётчик и совет не противоречат друг
// другу — это «с ограничениями».
func TestGeoTwoExits(t *testing.T) {
	servers := []geoServer{
		geoExit("a", "Общий", 0, map[string]string{"ai:claude_access": gYes, "access:netflix_access": gYes, "access:tiktok_access": gYes}),
		geoExit("b", "Общий", 0, map[string]string{"ai:claude_access": gNo, "access:netflix_access": gPart, "access:tiktok_access": gUnk}),
		geoExit("c", "Другой", 0, map[string]string{"ai:claude_access": gNo, "access:netflix_access": gNo, "access:tiktok_access": gNo}),
	}
	list := geoBoardOf(geoTestCfg(), servers).serviceList()
	for id, want := range map[string]string{
		"claude":  "👉 Лучше других: <b>Общий</b> — работает с ограничениями",
		"netflix": "👉 Лучше других: <b>Общий</b> — только контент самого Netflix",
		"tiktok":  "👉 Включите: <b>Общий</b>",
	} {
		if s := geoFind(t, list, id); s.Works != 1 || s.Total != 2 || s.Advice != want {
			t.Errorf("%s: %d из %d, %q", id, s.Works, s.Total, s.Advice)
		}
	}
}

func TestGeoStale(t *testing.T) {
	geoAt(t, "2026-12-25T10:00:00Z")
	for at, want := range map[string]string{"2026-12-22T10:00:01Z": "", "2026-12-20T10:00:00Z": "⏳ Проверка была 5 дн. назад, с тех пор могло измениться.", "": ""} {
		if got := geoStale("ru", at); got != want {
			t.Errorf("%s: %q", at, got)
		}
	}
}

// «С ограничениями» объясняется словами в обоих видах.
func TestGeoNotes(t *testing.T) {
	servers := []geoServer{geoExit("a", "A", 0, map[string]string{"access:netflix_access": gPart, "access:google_captcha": gPart, "access:reddit_guest": gNo,
		"ai:chatgpt_web": gYes, "ai:chatgpt_app": gNo, "access:youtube_premium_access": gPart})}
	list := geoBoardOf(geoTestCfg(), servers).serviceList()
	for id, want := range map[string]string{"netflix": "только контент самого Netflix", "google": "может попросить капчу", "reddit": "нужно войти в аккаунт",
		"chatgpt": "открывается только сайт", "youtube_premium": "работает с ограничениями"} {
		if text := geoServiceText("ru", geoFind(t, list, id)); !strings.Contains(text, "⚠️ A — "+want) {
			t.Errorf("%s: %s", id, text)
		}
	}
	servers[0].report.Blocks[model.GeoBlockAI] = []model.GeoItem{{ID: "chatgpt_web", State: gNo}, {ID: "chatgpt_app", State: gYes}}
	if note := geoCells(geoTestCfg(), servers[0].report)["chatgpt"].note; note != "geo.n_app" {
		t.Errorf("только приложение: %q", note)
	}
	if row := geoRow("ru", geoTestCfg(), model.GeoBlockAccess, model.GeoItem{ID: "netflix_access", State: gPart}); row.Text != "только контент самого Netflix" {
		t.Errorf("карточка сервера: %q", row.Text)
	}
}

func TestGeoSetsAndMarks(t *testing.T) {
	geoAt(t, "2026-12-24T12:00:00Z")
	servers := []geoServer{
		geoExit("a", "A", 0, map[string]string{"ai:chatgpt_web": gYes, "ai:chatgpt_app": gYes, "ai:claude_access": gNo, "ai:gemini_access": gUnk, "access:netflix_access": gPart, "access:youtube_premium_access": gYes}),
		geoExit("b", "B", 0, map[string]string{"ai:chatgpt_web": gYes, "ai:chatgpt_app": gYes, "ai:claude_access": gYes, "ai:gemini_access": gYes, "access:netflix_access": gYes, "access:youtube_premium_access": gYes}),
		geoExit("c", "C", 0, map[string]string{"ai:chatgpt_web": gNo, "ai:chatgpt_app": gNo, "ai:claude_access": gNo, "ai:gemini_access": gNo}),
	}
	cfg := geoTestCfg()
	sets := geoBoardOf(cfg, servers).setList()
	// О музыке ни на одном сервере ничего не известно.
	if len(sets) != 2 || geoServiceLabel("ru", sets[0]) != "🤖 Нейросети · 1 из 3" {
		t.Fatalf("подборки: %+v", sets)
	}
	const want = `🌍 <b>🤖 Нейросети</b>
🕒 Проверено 24.12.2026

👉 Включите: <b>B</b>

✅ <b>Работает всё</b>
✅ B

⚠️ <b>Работает не всё</b>
⚠️ A — не работает: Claude; не проверено: Gemini

🚫 <b>Недоступно</b>
🚫 C`
	if got := geoServiceText("ru", sets[0]); got != want {
		t.Fatalf("подборка:\n%s", got)
	}
	marks, legend := geoBoardOf(cfg, servers).marks()
	if !slices.Equal(marks, []string{"", "🤖🎬", ""}) || legend != "Метка у сервера — там работает всё из набора: 🤖 Нейросети, 🎬 Кино и видео." {
		t.Fatalf("метки: %q %q", marks, legend)
	}
	// Сервис, выключенный в «Что показывать», подборку не портит.
	cfg.Hidden = append(cfg.Hidden, "ai:claude_access", "ai:gemini_access")
	if marks, _ := geoBoardOf(cfg, servers).marks(); marks[0] != "🤖" {
		t.Fatalf("метки без выключенных: %q", marks)
	}
	// Сервис, у которого известна только страна, в подборке не считается.
	b := geoBoard{lang: "ru", cells: []map[string]geoSvcCell{{"chatgpt": {state: gYes}, "steam": {country: "de"}}}}
	if state, _ := b.setState(0, model.GeoSet{Services: []string{"chatgpt", "steam"}}); state != gYes {
		t.Fatalf("сервис без проверки доступа: %s", state)
	}
	cfg.View.Sets = []model.GeoSet{{ID: "s1", Name: "Без эмодзи", Services: []string{"chatgpt"}}}
	if marks, legend := geoBoardOf(cfg, servers).marks(); marks[1] != "" || legend != "" {
		t.Fatalf("метка без эмодзи: %q %q", marks, legend)
	}

	board := geoBoardOf(geoTestCfg(), servers)
	table := board.table(board.serviceList())
	if table == nil || !slices.Equal(table.Servers, []string{"A", "B", "C"}) {
		t.Fatalf("таблица: %+v", table)
	}
	for _, r := range table.Rows {
		if len(r.Cells) != 3 {
			t.Fatalf("ячеек: %+v", r)
		}
		if r.Name == "Netflix" && (r.Cells[0].Icon != "⚠️" || r.Cells[0].Text != "только контент самого Netflix" || r.Cells[1].Icon != "✅" || r.Cells[2].Icon != "❔") {
			t.Fatalf("Netflix: %+v", r.Cells)
		}
	}
	one := geoBoardOf(geoTestCfg(), servers[:1])
	if board.table(nil) != nil || one.table(one.serviceList()) != nil {
		t.Fatal("таблица, в которой нечего сравнивать")
	}
}

// Прежние настройки получают стандартные подборки, а убранные не возвращаются.
func TestGeoSetsUpgrade(t *testing.T) {
	load := func(sets string) model.GeoView {
		t.Helper()
		cfg, err := model.ConfigFromJSON([]byte(`{"geocheck":{"enabled":true,"days":3,"blocks":["ai"],"view":{"modes":["services"],"group":"country","columns":2` + sets + `},"init":true}}`))
		if err != nil {
			t.Fatal(err)
		}
		cfg.NormalizeGeoCheck()
		if !cfg.GeoCheck.Valid() {
			t.Fatal("настройки недопустимы")
		}
		return cfg.GeoCheck.View
	}
	if v := load(""); len(v.Sets) != 3 || v.HideAdvice || v.HideTable || v.HidePlans || v.HideWatch {
		t.Fatalf("старые настройки: %+v", v)
	}
	if v := load(`,"sets":[]`); v.Sets == nil || len(v.Sets) != 0 {
		t.Fatalf("убранные подборки: %+v", v.Sets)
	}
	for name, sets := range map[string][]model.GeoSet{
		"без названия":   {{ID: "s1"}},
		"дважды":         {{ID: "ai"}, {ID: "ai"}},
		"чужой код":      {{ID: "a:b", Name: "x"}},
		"сервис дважды":  {{ID: "ai", Services: []string{"a", "a"}}},
		"слишком много":  make([]model.GeoSet, model.GeoMaxSets+1),
		"длинное":        {{ID: "ai", Name: strings.Repeat("я", 41)}},
		"пустой сервис":  {{ID: "ai", Services: []string{""}}},
		"длинный сервис": {{ID: "ai", Services: []string{strings.Repeat("a", 65)}}},
	} {
		g := geoTestCfg()
		g.View.Sets = sets
		if g.Valid() {
			t.Errorf("%s: принято", name)
		}
	}
}

func TestGeoSetsAdmin(t *testing.T) {
	a, fm, _ := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	tap := func(data string) { t.Helper(); a.handleCallback(ctx, cb(100, data)) }
	say := func(text string) { a.handleMessage(ctx, msgText(100, text)) }
	set := func(id string) model.GeoSet {
		t.Helper()
		sets := a.geoCfg().View.Sets
		at := geoSetAt(sets, id)
		if at < 0 {
			t.Fatalf("нет подборки %s: %+v", id, sets)
		}
		return sets[at]
	}
	tap("gadm:look")
	if !hasCallback(fm, "gadm:sets") || !hasCallback(fm, "gadm:hints") {
		t.Fatal("нет входа в подборки и подсказки")
	}
	tap("gadm:st:ai")
	tap("gadm:stt:ai:claude")
	if !slices.Equal(set("ai").Services, []string{"chatgpt", "gemini"}) {
		t.Fatalf("состав: %+v", set("ai"))
	}
	a.handleCallback(ctx, cb(geoUser, "geo:s:set:ai"))
	if !strings.Contains(fm.last(), "🤖 Нейросети") || !strings.Contains(fm.last(), "Подойдёт любой") || hasCallback(fm, "geo:w:set:ai") {
		t.Fatalf("подборка у пользователя: %s", fm.last())
	}
	a.handleCallback(ctx, cb(geoUser, "geo:m:servers"))
	if !strings.Contains(fm.last(), "всё из набора: 🤖 Нейросети") || !strings.Contains(strings.Join(slices.Concat(kbLabels(fm.lastKB)...), "|"), "· 🤖") {
		t.Fatalf("метки: %s %v", fm.last(), kbLabels(fm.lastKB))
	}

	tap("gadm:sta")
	say("🎧  Подкасты")
	tap("gadm:stt:s1:spotify")
	if s := set("s1"); s.Name != "🎧 Подкасты" || !slices.Equal(s.Services, []string{"spotify"}) {
		t.Fatalf("новая: %+v", s)
	}
	tap("gadm:stn:s1")
	say("-")
	if set("s1").Name != "🎧 Подкасты" {
		t.Fatal("своя подборка осталась без названия")
	}
	tap("gadm:stn:ai")
	say("ИИ")
	tap("gadm:stn:ai")
	say("-")
	if set("ai").Name != "" {
		t.Fatal("стандартное название не вернулось")
	}
	for _, id := range []string{"ai", "video", "music", "s1"} {
		tap("gadm:stx:" + id)
	}
	if s := a.geoCfg().View.Sets; s == nil || len(s) != 0 || len(a.MiniGeo(ctx, geoUser).Sets) != 0 {
		t.Fatalf("удалённые: %+v", s)
	}
	tap("gadm:strst")
	if len(a.geoCfg().View.Sets) != 3 {
		t.Fatal("стандартные не вернулись")
	}

	for _, what := range []string{"advice", "plans", "watch", "table"} {
		tap("gadm:hide:" + what)
	}
	if v := a.geoCfg().View; !v.HideAdvice || !v.HidePlans || !v.HideWatch || !v.HideTable || v.HideNo || v.HideUnknown {
		t.Fatalf("подсказки: %+v", v)
	}
	dto := a.MiniGeo(ctx, geoUser)
	if dto.Table != nil || dto.Services[0].Watch != nil || dto.Services[0].Advice != "" || dto.Sets[0].Advice != "" {
		t.Fatalf("выключенное показано: %+v", dto)
	}

	// Настройки без подборок не принимаются: иначе они молча пропали бы.
	g := a.geoCfg()
	g.View.Sets = nil
	if err := a.AdminWebSetGeoCheck(ctx, g); !errors.Is(err, errGeoInvalid) || len(a.geoCfg().View.Sets) != 3 {
		t.Fatalf("подборки потеряны: %v", err)
	}
	if d := a.AdminWebGeoCheck(ctx); !slices.Contains(d.Checkable, "netflix") || slices.Contains(d.Checkable, "steam") || slices.Contains(d.Checkable, "api_openai") || d.SetNames["ai"] == "" {
		t.Fatalf("веб-админка: %+v %+v", d.Checkable, d.SetNames)
	}
}

// Карточка тарифа до покупки: что работает на его серверах.
func TestGeoPlanWorks(t *testing.T) {
	a, _, _ := geoApp(t)
	t.Cleanup(i18n.ResetOverrides)
	ctx := context.Background()
	works := func(terms ...[]string) []string { return a.geoPlanServices(ctx, "ru", terms...) }
	all := []string{"sq-all"}
	if works(all) != nil {
		t.Fatal("строка без единой проверки")
	}
	a.geoOnce(ctx)
	p := &model.Plan{Code: "base", IntSquads: []string{"sq-all"}, Durations: []model.PlanDuration{{Months: 1, Base: "100"}, {Months: 3, Base: "250"}}}
	text := a.planGeoText(ctx, "ru", p)
	if !strings.Contains(text, "✅ <b>Работают:</b> ChatGPT, Gemini, Netflix, TikTok, Google, Spotify, Reddit") {
		t.Fatalf("карточка: %q", text)
	}
	// Claude закрыт, YouTube Premium с ограничениями, у Steam проверяется только страна.
	for _, name := range []string{"Claude", "YouTube Premium", "Steam"} {
		if slices.Contains(works(all), name) {
			t.Errorf("обещан %s", name)
		}
	}
	if got := works([]string{"нет"}); len(got) != 0 {
		t.Fatalf("тариф без серверов: %v", got)
	}
	// Обещается только то, что есть у каждого срока.
	if got := works(all, []string{"нет"}); len(got) != 0 {
		t.Fatalf("срок без серверов: %v", got)
	}

	set := func(edit func(*model.GeoCheckConfig)) {
		t.Helper()
		if err := a.editGeo(ctx, func(g *model.GeoCheckConfig) error { edit(g); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	set(func(g *model.GeoCheckConfig) {
		g.View.Services = []model.GeoServiceView{{ID: "spotify", Name: "🎧 Музыка"}, {ID: "chatgpt", Hidden: true}}
	})
	if got := works(all); got[0] != "Музыка" || slices.Contains(got, "ChatGPT") {
		t.Fatalf("порядок и названия: %v", got)
	}
	// Давним проверкам перед покупкой веры нет.
	at := time.Now().Add(15 * 24 * time.Hour).Format(time.RFC3339)
	geoAt(t, at)
	if got := works(all); len(got) != 0 {
		t.Fatalf("давняя проверка: %v", got)
	}
	geoNow = time.Now
	if _, err := a.AdminWebTextChange(ctx, "geo.plan", "hide", "", "ru", true); err != nil {
		t.Fatal(err)
	}
	if works(all) != nil {
		t.Fatal("убранная в текстах строка осталась на страницах")
	}
	i18n.ResetOverrides()
	set(func(g *model.GeoCheckConfig) { g.View.HidePlans = true })
	if strings.Contains(a.planGeoText(ctx, "ru", p), "Работают") {
		t.Fatal("выключенная строка показана")
	}
}

// Сервер не на связи не советуют и не обещают в тарифе.
func TestGeoOfflineServers(t *testing.T) {
	a, _, _ := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	topo, err := a.geoTopology(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	// Мост работает, а его выход через DE — нет.
	for i := range topo.nodes {
		topo.nodes[i].Connected = topo.nodes[i].UUID != geoDE
	}
	cfg := a.geoCfg()
	cfg.Exits = map[string]string{geoRU + "/ib-ru-de": geoDE}
	for _, s := range geoServers(cfg, topo, a.geoReports(ctx), []string{"sq-all"}) {
		if s.exit == geoDE && !s.off["🇷🇺 → 🇩🇪 Мост <1>"] {
			t.Error("мост без выхода советуется")
		}
	}
	// Два хоста с одним названием и выходом: один из путей к нему не работает.
	for i := range topo.nodes {
		topo.nodes[i].Connected = topo.nodes[i].UUID != geoRU
	}
	cfg.Exits = map[string]string{geoRU + "/ib-ru-nl": geoNL}
	same := *topo
	same.hosts = slices.Clone(topo.hosts)
	slices.Reverse(same.hosts)
	for i := range same.hosts {
		if same.hosts[i].Remark == "🇷🇺 → 🇳🇱 Мост" {
			same.hosts[i].Remark = "🇳🇱 Нидерланды"
		}
	}
	for _, s := range geoServers(cfg, &same, a.geoReports(ctx), []string{"sq-all"}) {
		if s.exit == geoNL && !s.off["🇳🇱 Нидерланды"] {
			t.Error("советуется сервер, у которого работает не каждый путь")
		}
	}
	for i := range topo.nodes {
		topo.nodes[i].Connected = topo.nodes[i].UUID == geoNL
	}
	servers := geoServers(a.geoCfg(), topo, a.geoReports(ctx), []string{"sq-all"})
	for _, s := range servers {
		for _, n := range s.names {
			// Мост RU → NL выключен вместе со своей нодой.
			if want := n != "🇳🇱 Нидерланды"; s.off[n] != want {
				t.Errorf("%s: не на связи = %v", n, s.off[n])
			}
		}
	}
	if s := geoFind(t, newGeoBoard("ru", a.geoCfg(), a.geoReports(ctx), servers).serviceList(), "spotify"); s.Advice != "👉 Включите: <b>🇳🇱 Нидерланды</b>" {
		t.Fatalf("совет: %q", s.Advice)
	}
}

func TestGeoRemember(t *testing.T) {
	report := func(claude, spotify string) model.GeoReport {
		return geoExit("a", "A", 0, map[string]string{"ai:claude_access": claude, "access:spotify_signup": spotify}).report
	}
	first := report(gYes, gNo)
	if got := geoRemember(model.GeoReport{}, &first); len(got) != 0 {
		t.Fatalf("первая проверка: %v", got)
	}
	// Сбой проверки — не изменение, но и прежний ответ не забыт.
	second := report(gUnk, gNo)
	if got := geoRemember(first, &second); len(got) != 0 || second.Last["claude"] != gYes {
		t.Fatalf("сбой: %v %v", got, second.Last)
	}
	third := report(gNo, gYes)
	if got := geoRemember(second, &third); len(got) != 2 || got["claude"] != gNo || got["spotify"] != gYes {
		t.Fatalf("изменения: %v", got)
	}
}

func TestGeoWatchText(t *testing.T) {
	servers := []geoServer{
		geoExit("a", "A", 0, map[string]string{"ai:claude_access": gNo, "access:netflix_access": gPart}),
		geoExit("b", "<B>", 0, map[string]string{"ai:claude_access": gYes, "access:netflix_access": gYes}),
	}
	changed := geoChanges{"a": {"claude": gNo, "netflix": gPart, "spotify": gNo}, "gone": {"claude": gNo}}
	const want = `🔔 <b>Изменения в ваших сервисах</b>

🚫 <b>Claude</b> больше не работает: A
👉 Включите: <b>&lt;B&gt;</b>

⚠️ <b>Netflix</b> теперь с ограничениями: A — только контент самого Netflix
👉 Включите: <b>&lt;B&gt;</b>`
	if got := geoBoardOf(geoTestCfg(), servers).watchText([]string{"claude", "netflix"}, changed); got != want {
		t.Fatalf("уведомление:\n%s", got)
	}
	if got := geoBoardOf(geoTestCfg(), servers).watchText([]string{"claude"}, geoChanges{"b": {"claude": gYes}}); got != "🔔 <b>Изменения в ваших сервисах</b>\n\n✅ <b>Claude</b> снова работает: &lt;B&gt;" {
		t.Fatalf("вернулся:\n%s", got)
	}
	if got := geoBoardOf(geoTestCfg(), servers).watchText([]string{"spotify"}, changed); got != "" {
		t.Fatalf("сервис, которого нет: %s", got)
	}
	// Для пользователя ничего не изменилось: строка, из-за которой состояние
	// стало другим, выключена в «Что показывать».
	if got := geoBoardOf(geoTestCfg(), servers).watchText([]string{"claude"}, geoChanges{"b": {"claude": gPart}}); got != "" {
		t.Fatalf("изменение скрытой строки: %s", got)
	}
	// Сервис, который администратор скрыл, у пользователя не показывается —
	// и писать о нём нечего.
	hidden := geoTestCfg()
	hidden.View.Services = []model.GeoServiceView{{ID: "claude", Hidden: true}}
	if got := geoBoardOf(hidden, servers).watchText([]string{"claude"}, changed); got != "" {
		t.Fatalf("скрытый сервис: %s", got)
	}
}

func TestGeoWatch(t *testing.T) {
	a, fm, p := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	a.handleCallback(ctx, cb(geoUser, "geo:list"))
	if !hasCallback(fm, "geo:wl") {
		t.Fatal("нет кнопки «Мои сервисы»")
	}
	a.handleCallback(ctx, cb(geoUser, "geo:wl"))
	if !strings.Contains(fm.last(), "раз в 7 дн.") || !hasCallback(fm, "geo:wt:spotify") || hasCallback(fm, "geo:wt:steam") {
		t.Fatalf("список: %s %v", fm.last(), kbLabels(fm.lastKB))
	}
	a.handleCallback(ctx, cb(geoUser, "geo:wt:spotify"))
	if b, _ := geoBtn(fm, "geo:wt:spotify"); !strings.HasPrefix(b.Text, "☑️") {
		t.Fatalf("не отмечен: %q", b.Text)
	}
	a.handleCallback(ctx, cb(geoUser, "geo:s:spotify"))
	if b, _ := geoBtn(fm, "geo:w:spotify"); b.Text != "🔕 Не сообщать" {
		t.Fatalf("кнопка сервиса: %q", b.Text)
	}
	if r := a.MiniGeoWatch(ctx, geoUser, "claude", true); !r.OK {
		t.Fatalf("страница: %+v", r)
	}
	if list := a.MiniGeo(ctx, geoUser).Services; !*geoFind(t, list, "claude").Watch || *geoFind(t, list, "netflix").Watch || geoFind(t, list, "steam").Watch != nil {
		t.Fatalf("страница: %+v", list)
	}
	for _, bad := range []web.MiniActionDTO{a.MiniGeoWatch(ctx, geoUser, "steam", true), a.MiniGeoWatch(ctx, geoUser, "нет", true), a.MiniGeoWatch(ctx, -5, "claude", true)} {
		if bad.OK || bad.Error == "" {
			t.Fatalf("принято лишнее: %+v", bad)
		}
	}

	pass := func(old, now string) string {
		t.Helper()
		p.mu.Lock()
		if !strings.Contains(p.report, old) {
			p.mu.Unlock()
			t.Fatalf("в отчёте нет %s", old)
		}
		p.report = strings.Replace(p.report, old, now, 1)
		p.mu.Unlock()
		before := len(fm.texts)
		a.geo.mu.Lock()
		a.geo.forced = true
		a.geo.mu.Unlock()
		a.geoOnce(ctx)
		return strings.Join(fm.texts[before:], "\n---\n")
	}
	const signupYes, signupNo = `"Spotify signup", "kind": "availability", "ipv4": {"value": "yes"}`, `"Spotify signup", "kind": "availability", "ipv4": {"value": "no"}`
	if got := pass(signupYes, signupNo); strings.Count(got, "🔔") != 1 || !strings.Contains(got, "<b>Spotify</b> больше не работает") || !strings.Contains(got, "ни на одном вашем сервере") {
		t.Fatalf("пропал: %q", got)
	}
	if got := pass(signupNo, signupNo); got != "" {
		t.Fatalf("без изменений: %q", got)
	}
	if got := pass(signupNo, signupYes); !strings.Contains(got, "<b>Spotify</b> снова работает") {
		t.Fatalf("вернулся: %q", got)
	}
	// Подписка кончилась — писать не о чем.
	p.setUser(`"status":"EXPIRED","expireAt":"2020-01-01T00:00:00.000Z"`, "sq-all")
	if got := pass(signupYes, signupNo); got != "" {
		t.Fatalf("без подписки: %q", got)
	}
	p.setUser(geoActive, "sq-all")
	if err := a.store.SetBlocked(ctx, geoUser, true); err != nil {
		t.Fatal(err)
	}
	if got := pass(signupNo, signupYes); got != "" {
		t.Fatalf("заблокированному: %q", got)
	}
}

func TestGeoWatchPanelDown(t *testing.T) {
	a, fm, p := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	a.handleCallback(ctx, cb(geoUser, "geo:w:claude"))
	st, _ := a.geoStore()
	before := len(fm.texts)
	p.mu.Lock()
	p.refuse = http.StatusForbidden
	p.mu.Unlock()
	a.geo.forced = true
	a.geoOnce(ctx)
	if len(fm.texts) != before {
		t.Fatalf("сбой проверки принят за изменение: %v", fm.texts[before:])
	}
	if list, err := st.ListGeoWatch(ctx, geoUser); err != nil || !slices.Equal(list, []string{"claude"}) {
		t.Fatalf("отмеченные: %v %v", list, err)
	}
}
