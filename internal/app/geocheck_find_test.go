package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"remnabot/internal/model"
	"remnabot/internal/web"
)

// geoFindBoard — три сервера: Spotify, его страны и база MaxMind.
func geoFindBoard(edit func(*model.GeoCheckConfig)) geoBoard {
	exit := func(name, spotify, country, base string) geoServer {
		return geoServer{exit: name, hosts: geoHosts(name), report: model.GeoReport{NodeUUID: name, CheckedAt: "2026-12-24T10:00:00Z", Blocks: map[string][]model.GeoItem{
			model.GeoBlockAccess:   {{ID: "spotify_signup", Name: "Spotify signup", State: spotify}},
			model.GeoBlockServices: {{ID: "spotify", Name: "Spotify", Country: country}, {ID: "steam", Name: "Steam", Country: country}},
			model.GeoBlockGeoIP:    {{ID: "maxmind", Name: "MaxMind", Country: base}},
		}}}
	}
	cfg := geoTestCfg()
	if edit != nil {
		edit(&cfg)
	}
	servers := []geoServer{exit("A", gNo, "de", "de"), exit("B", gYes, "de", "nl"), exit("C", gPart, "nl", "nl")}
	return newGeoWideBoard("ru", cfg, geoReportsOf(servers), servers)
}

func geoScreenOf(id string, edit func(*model.GeoScreen)) model.GeoScreen {
	s, _ := model.GeoView{Screens: model.GeoDefaultScreens()}.Screen(id)
	if edit != nil {
		edit(&s)
	}
	return s
}

// geoFound — ответ одной строкой: «группа: сервер[страна]тон, …; группа: …».
func geoFound(dto web.MiniGeoFindDTO) string {
	var groups []string
	for _, g := range dto.Groups {
		var rows []string
		for _, r := range g.Rows {
			row := r.Name
			if r.Country != nil {
				row += "[" + r.Country.Code + "]"
			}
			rows = append(rows, row+r.Tone)
		}
		groups = append(groups, geoPlain(g.Title)+": "+strings.Join(rows, ", "))
	}
	return strings.Join(groups, "; ")
}

func TestGeoFindScreens(t *testing.T) {
	spotify, maxmind := geoKey("spotify"), geoKey("geoip:maxmind")
	for title, tc := range map[string]struct {
		id     string
		edit   func(*model.GeoScreen)
		sel    web.MiniGeoSel
		want   string
		source string
	}{
		"где доступен":   {"works", nil, web.MiniGeoSel{}, "Spotify: B[de]ok, C[nl]warn", "spotify"},
		"где полностью":  {"works", func(s *model.GeoScreen) { s.Access = model.GeoAccessFull }, web.MiniGeoSel{}, "Spotify: B[de]ok", "spotify"},
		"по базе":        {"bases", nil, web.MiniGeoSel{}, "A: MaxMind[de]; B: MaxMind[nl]; C: MaxMind[nl]", "geoip:maxmind"},
		"выбран сервер":  {"find", nil, web.MiniGeoSel{Server: geoKey("A")}, "Spotify: A[de]bad; Steam: A[de]", ""},
		"сервис, страна": {"find", nil, web.MiniGeoSel{Source: spotify, Country: "nl"}, "Spotify: C[nl]warn", "spotify"},
		"по странам":     {"country", nil, web.MiniGeoSel{Source: spotify}, "🇩🇪 Германия: A, B; 🇳🇱 Нидерланды: C", "spotify"},
		"по странам, все": {"country", nil, web.MiniGeoSel{},
			"🇩🇪 Германия: A — Spotify, B — Spotify, A — Steam, B — Steam; 🇳🇱 Нидерланды: C — Spotify, C — Steam", ""},
		"свой экран: база на двух серверах": {"find", func(s *model.GeoScreen) {
			s.Sources, s.Servers, s.Show = []string{"geoip:maxmind", "spotify"}, []string{"h-A", "h-B"}, model.GeoShowCountry
		}, web.MiniGeoSel{Source: maxmind}, "MaxMind: A[de], B[nl]", "geoip:maxmind"},
		"только страна NL":     {"country", func(s *model.GeoScreen) { s.Countries = []string{"nl"} }, web.MiniGeoSel{Source: spotify}, "🇳🇱 Нидерланды: C", "spotify"},
		"устаревший выбор":     {"works", nil, web.MiniGeoSel{Source: "нет", Country: "de"}, "Spotify: B[de]ok, C[nl]warn", "spotify"},
		"доступ — без стран":   {"works", func(s *model.GeoScreen) { s.Show = model.GeoShowAccess }, web.MiniGeoSel{}, "Spotify: Bok, Cwarn", "spotify"},
		"ничего не подходит":   {"country", func(s *model.GeoScreen) { s.Countries = []string{"fr"} }, web.MiniGeoSel{}, "", ""},
		"доступ — только пров": {"find", func(s *model.GeoScreen) { s.Show = model.GeoShowAccess }, web.MiniGeoSel{}, "Spotify: Bok, Cwarn, Abad", "spotify"},
	} {
		dto := geoFindBoard(nil).find(geoScreenOf(tc.id, tc.edit), tc.sel)
		if got := geoFound(dto); got != tc.want || dto.Source != tc.source {
			t.Errorf("%s: %q, источник %q", title, got, dto.Source)
		}
	}
}

// У сервера два выхода с разными ответами: строка одна, и совет ей не
// противоречит.
func TestGeoFindTwoExits(t *testing.T) {
	country := func(s geoServer, code string) geoServer {
		s.report.Blocks[model.GeoBlockServices] = []model.GeoItem{{ID: "spotify", Name: "Spotify", Country: code}}
		return s
	}
	two := []geoServer{
		country(geoExit("a", "Общий", 0, map[string]string{"access:spotify_signup": gYes}), "de"),
		country(geoExit("b", "Общий", 0, map[string]string{"access:spotify_signup": gYes}), "nl"),
	}
	if got := geoFound(newGeoWideBoard("ru", geoTestCfg(), geoReportsOf(two), two).find(geoScreenOf("find", func(s *model.GeoScreen) { s.Show = model.GeoShowAccess }), web.MiniGeoSel{})); got != "Spotify: Общийok" {
		t.Fatalf("без страны выходы одинаковы: %q", got)
	}

	servers := []geoServer{
		geoExit("a", "Общий", 0, map[string]string{"access:spotify_signup": gYes}),
		geoExit("b", "Общий", 0, map[string]string{"access:spotify_signup": gNo}),
		geoExit("c", "Другой", 0, map[string]string{"access:spotify_signup": gNo}),
	}
	b := newGeoWideBoard("ru", geoTestCfg(), geoReportsOf(servers), servers)
	dto := b.find(geoScreenOf("find", nil), web.MiniGeoSel{})
	if got := geoFound(dto); got != "Spotify: Общийwarn, Другойbad" || !strings.Contains(dto.Advice, "Общий") {
		t.Fatalf("%q, %q", got, dto.Advice)
	}
	if got := geoFound(b.find(geoScreenOf("works", func(s *model.GeoScreen) { s.Access = model.GeoAccessFull }), web.MiniGeoSel{})); got != "" {
		t.Fatalf("работает не каждый путь: %q", got)
	}
}

// Показаны не все серверы — «любой» и «ни один» сказать нельзя.
func TestGeoFindAdvice(t *testing.T) {
	var servers []geoServer
	for name, state := range map[string]string{"A": gYes, "B": gYes, "C": gNo, "D": gNo} {
		s := geoExit(name, name, 0, map[string]string{"access:spotify_signup": state})
		s.report.Blocks[model.GeoBlockServices] = []model.GeoItem{{ID: "spotify", Name: "Spotify", Country: map[string]string{gYes: "de", gNo: "ru"}[state]}}
		servers = append(servers, s)
	}
	slices.SortFunc(servers, func(x, y geoServer) int { return strings.Compare(x.exit, y.exit) })
	b := newGeoWideBoard("ru", geoTestCfg(), geoReportsOf(servers), servers)
	for country, want := range map[string]string{"": "👉 Включите: <b>A</b>", "de": "👉 Включите: <b>A</b>", "ru": ""} {
		if dto := b.find(geoScreenOf("find", nil), web.MiniGeoSel{Country: country}); dto.Advice != want {
			t.Errorf("%q: %q", country, dto.Advice)
		}
	}
}

// Варианты выбора сужаются под остальные: пустого ответа не выбрать.
func TestGeoFindPicks(t *testing.T) {
	picks := func(dto web.MiniGeoFindDTO) string {
		var out []string
		for _, p := range dto.Picks {
			var names []string
			for _, o := range p.Options {
				names = append(names, o.Name)
			}
			out = append(out, p.Dim+"="+strings.Join(names, ","))
		}
		return strings.Join(out, " ")
	}
	b := geoFindBoard(nil)
	if got := picks(b.find(geoScreenOf("find", nil), web.MiniGeoSel{})); got != "source=Spotify,Steam country=🇩🇪 Германия,🇳🇱 Нидерланды server=A,B,C" {
		t.Errorf("всё: %s", got)
	}
	if got := picks(b.find(geoScreenOf("find", nil), web.MiniGeoSel{Country: "nl"})); got != "source=Spotify,Steam country=🇩🇪 Германия,🇳🇱 Нидерланды" {
		t.Errorf("страна: %s", got)
	}
	if dto := b.find(geoScreenOf("bases", nil), web.MiniGeoSel{}); dto.Picks[0].Title != "🖥 Сервер" {
		t.Errorf("базы: %+v", dto.Picks)
	}
	// Два выбора порознь есть, а вместе — нет: ответ пуст, оба видны и снимаются.
	if dto := b.find(geoScreenOf("find", nil), web.MiniGeoSel{Server: geoKey("A"), Country: "nl"}); len(dto.Groups) != 0 || dto.Note != "Подходящих серверов сейчас нет." ||
		picks(dto) != "country=🇩🇪 Германия,🇳🇱 Нидерланды server=A,C" {
		t.Errorf("несовместимое: %q %s", dto.Note, picks(dto))
	}
	dto := b.find(geoScreenOf("find", func(s *model.GeoScreen) { s.Sources = []string{"geoip:maxmind", "country:consensus"} }), web.MiniGeoSel{Source: geoKey("geoip:maxmind")})
	if dto.Picks[0].Title != "📍 База" || dto.Picks[0].Value == "" {
		t.Errorf("только базы: %+v", dto.Picks)
	}
}

// Скрытое админом: «Что показывать» действует всегда, скрытый сервис есть
// только там, где админ назвал его сам.
func TestGeoFindHidden(t *testing.T) {
	b := geoFindBoard(func(g *model.GeoCheckConfig) {
		g.Hidden = []string{"services:steam"}
		g.View.Services = []model.GeoServiceView{{ID: "spotify", Hidden: true}}
		g.Blocks = []string{model.GeoBlockCountry}
	})
	if got := geoFound(b.find(geoScreenOf("find", nil), web.MiniGeoSel{})); got != "" {
		t.Errorf("скрытое показано: %s", got)
	}
	if got := geoFound(b.find(geoScreenOf("works", func(s *model.GeoScreen) { s.Sources = []string{"spotify", "steam"} }), web.MiniGeoSel{})); got != "Spotify: B[de]ok, C[nl]warn" {
		t.Errorf("названный сервис: %s", got)
	}
}

// «Не показывать недоступные» действует и на экранах конструктора, а «Проверено»
// говорит только о показанных серверах.
func TestGeoFindShown(t *testing.T) {
	b := geoFindBoard(func(g *model.GeoCheckConfig) { g.View.HideNo = true })
	b.servers[0].report.CheckedAt = "2026-12-01T10:00:00Z"
	dto := b.find(geoScreenOf("find", nil), web.MiniGeoSel{Source: geoKey("spotify")})
	if got := geoFound(dto); got != "Spotify: B[de]ok, C[nl]warn" || dto.Checked != "Проверено 24.12.2026" {
		t.Fatalf("%s, %s", got, dto.Checked)
	}
}

// Много ответов без выбора — просьба уточнить, предел страницы — счётчик.
func TestGeoFindLimits(t *testing.T) {
	var servers []geoServer
	for i := range 400 {
		s := geoExit(fmt.Sprintf("n%d", i), fmt.Sprintf("Сервер %d", i), 0, map[string]string{"access:spotify_signup": gYes})
		servers = append(servers, s)
	}
	b := newGeoWideBoard("ru", geoTestCfg(), geoReportsOf(servers), servers)
	screen := geoScreenOf("works", func(s *model.GeoScreen) { s.Pick = []string{model.GeoDimSource, model.GeoDimServer} })
	if dto := b.find(screen, web.MiniGeoSel{}); len(dto.Groups) != 0 || dto.Note != "Вариантов много. Уточните выбор." {
		t.Fatalf("без выбора: %q %d", dto.Note, len(dto.Groups))
	}
	dto := b.find(screen, web.MiniGeoSel{Source: geoKey("spotify")})
	if text := geoFindText("ru", dto); len([]rune(text)) > 4096 || strings.Count(text, "…и ещё: ") != 1 || dto.Note != "" {
		t.Fatalf("сообщение: %d", len([]rune(text)))
	}
	if page := geoFindPage(b, screen, web.MiniGeoSel{Source: geoKey("spotify")}); len(page.Groups[0].Rows) != 300 || page.Note != "…и ещё: 100" {
		t.Fatalf("предел: %q %d", page.Note, len(page.Groups[0].Rows))
	}
	// Выбирать не из чего — ответ показывается весь.
	screen.Pick = []string{model.GeoDimSource}
	if dto := b.find(screen, web.MiniGeoSel{}); len(dto.Picks) != 0 || len(dto.Groups) != 1 {
		t.Fatalf("без списков: %+v", dto.Note)
	}
}

func TestGeoFindChat(t *testing.T) {
	a, fm, _ := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	tap := func(data string) {
		t.Helper()
		if len(data) > cbMaxLen {
			t.Fatalf("%q длиннее предела Telegram", data)
		}
		a.handleCallback(ctx, cb(geoUser, data))
	}
	spotify := geoKey("spotify")
	tap("geo:m:find")
	if !strings.Contains(fm.last(), "🔎 Подбор сервера") || !hasCallback(fm, "geo:psource:find:::") {
		t.Fatalf("экран: %s %v", fm.last(), kbLabels(fm.lastKB))
	}
	tap("geo:psource:find:::")
	if b, _ := geoBtn(fm, "geo:f:find::"+spotify+":"); !strings.HasSuffix(b.Text, "Spotify") {
		t.Fatalf("выбор: %v", kbLabels(fm.lastKB))
	}
	tap("geo:f:find::" + spotify + ":")
	if !strings.Contains(fm.last(), "Проверено") || !strings.Contains(fm.last(), "👍 Подойдёт любой ваш сервер") || !strings.Contains(fm.last(), "✅ 🇳🇱 Нидерланды — 🇳🇱 Нидерланды") || !hasCallback(fm, "geo:fw:find::"+spotify+":") {
		t.Fatalf("ответ: %s %v", fm.last(), kbLabels(fm.lastKB))
	}
	tap("geo:fw:find::" + spotify + ":")
	if b, _ := geoBtn(fm, "geo:fw:find::"+spotify+":"); b.Text != "🔕 Не сообщать" || !slices.Equal(a.geoWatched(ctx, geoUser), []string{"spotify"}) {
		t.Fatalf("уведомления: %q", b.Text)
	}
	// Сброшенный выбор — снова начальный экран; выключенный экран не открыть.
	tap("geo:f:find:::")
	if !hasCallback(fm, "geo:m:services") {
		t.Fatalf("сброс: %v", kbLabels(fm.lastKB))
	}
	tap("geo:f:works:::")
	if strings.Contains(fm.last(), "Где работает") {
		t.Fatalf("выключенный экран: %s", fm.last())
	}
	if dto := a.MiniGeoFind(ctx, geoUser, web.MiniGeoSel{Screen: "find", Source: spotify}); len(dto.Groups) != 1 || dto.Source != "spotify" || strings.Contains(dto.Advice, "<b>") {
		t.Fatalf("страница: %+v", dto)
	}
	if dto := a.MiniGeoFind(ctx, geoUser, web.MiniGeoSel{Screen: "works"}); len(dto.Groups) != 0 || dto.Note == "" {
		t.Fatalf("страница выключенного: %+v", dto)
	}
	// Подписка на экране, где выбирать нечего, оставляет человека на нём же.
	a.botCfg.GeoCheck.View.Screens[1].Sources, a.botCfg.GeoCheck.View.Modes = []string{"spotify"}, []string{"works", "find"}
	tap("geo:list")
	tap("geo:fw:works:::")
	if !hasCallback(fm, "geo:m:find") || !strings.Contains(fm.last(), "Где работает") {
		t.Fatalf("после подписки: %s %v", fm.last(), kbLabels(fm.lastKB))
	}
	// Есть только экраны конструктора — вход в «Мои сервисы» остаётся.
	a.botCfg.GeoCheck.View.Modes = []string{"find"}
	tap("geo:list")
	if !hasCallback(fm, "geo:wl") {
		t.Fatalf("нет «Моих сервисов»: %v", kbLabels(fm.lastKB))
	}
	a.botCfg.GeoCheck.View.Modes = []string{"services", "find"}
	if dto := a.MiniGeo(ctx, geoUser); len(dto.Screens) != 1 || dto.Screens[0].Icon != "🔎" || !slices.Contains(dto.Modes, "find") {
		t.Fatalf("виды: %+v %v", dto.Screens, dto.Modes)
	}
}

func TestGeoScreensAdmin(t *testing.T) {
	a, fm, _ := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	tap := func(data string) {
		t.Helper()
		if len(data) > cbMaxLen {
			t.Fatalf("%q длиннее предела Telegram", data)
		}
		a.handleCallback(ctx, cb(100, data))
	}
	tap("gadm:scr")
	tap("gadm:scnew")
	a.handleMessage(ctx, msgText(100, "-"))
	if len(a.geoCfg().View.Screens) != 4 || !strings.Contains(fm.last(), "Пришлите название") || strings.Contains(fm.last(), "стандартное") {
		t.Fatalf("экран без названия: %s", fm.last())
	}
	a.handleMessage(ctx, msgText(100, "🎧 Мой Spotify"))
	tap("gadm:scl:s1:source:0")
	tap("gadm:sct:s1:source:" + geoKey("spotify"))
	tap("gadm:scl:s1:country:0")
	tap("gadm:sct:s1:country:" + geoKey("nl"))
	for _, data := range []string{"gadm:scs:s1", "gadm:sca:s1", "gadm:scg:s1", "gadm:scp:s1:server", "gadm:scf:s1", "gadm:scu:s1"} {
		tap(data)
	}
	s, _ := a.geoCfg().View.Screen("s1")
	if want := (model.GeoScreen{ID: "s1", Name: "🎧 Мой Spotify", Kind: "service", Sources: []string{"spotify"}, Servers: []string{}, Countries: []string{"nl"},
		Pick: []string{"source", "country"}, Show: "access", Access: "works", Group: "country"}); fmt.Sprint(s) != fmt.Sprint(want) {
		t.Fatalf("экран: %+v", s)
	}
	if got := a.geoCfg().View.Modes; !slices.Equal(got, []string{"services", "servers", "s1", "find"}) {
		t.Fatalf("порядок: %v", got)
	}
	a.handleCallback(ctx, cb(geoUser, "geo:m:s1"))
	if !strings.Contains(fm.last(), "🎧 Мой Spotify") || !strings.Contains(fm.last(), "<b>Нидерланды</b>") {
		t.Fatalf("у пользователя: %s", fm.last())
	}
	tap("gadm:scc:s1:source")
	tap("gadm:sck:s1")
	if s, _ := a.geoCfg().View.Screen("s1"); len(s.Sources) != 0 || s.Kind != model.GeoKindBase {
		t.Fatalf("источники: %+v", s)
	}
	// Удалённый экран уходит из видов, стандартные возвращаются.
	tap("gadm:scx:s1")
	tap("gadm:scx:works")
	tap("gadm:scrst")
	v := a.geoCfg().View
	if len(v.Screens) != 4 || slices.Contains(v.Modes, "s1") {
		t.Fatalf("сброс: %+v", v)
	}
	dto, err := a.AdminWebGeoFind(ctx, geoScreenOf("works", nil), web.MiniGeoSel{Source: geoKey("spotify")})
	if err != nil || len(dto.Groups) != 1 {
		t.Fatalf("предпросмотр: %v %+v", err, dto)
	}
}
