package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/web"
)

func geoBtn(fm *fakeMsg, data string) (models.InlineKeyboardButton, bool) {
	for _, row := range fm.lastKB {
		for _, b := range row {
			if b.CallbackData == data {
				return b, true
			}
		}
	}
	return models.InlineKeyboardButton{}, false
}

// geoSpotify — DE: Spotify видит Германию; NL: видит Нидерланды; RU: не
// пускает; четвёртый выход не проверен.
func geoSpotify() ([]geoServer, map[string]model.GeoReport) {
	report := func(at, country, signup string) model.GeoReport {
		r := model.GeoReport{CheckedAt: at, Blocks: map[string][]model.GeoItem{}}
		if country != "" {
			r.Blocks[model.GeoBlockServices] = []model.GeoItem{{ID: "spotify", Name: "Spotify", Country: country}, {ID: "steam", Name: "Steam", Country: country}}
		}
		if signup != "" {
			r.Blocks[model.GeoBlockAccess] = []model.GeoItem{{ID: "spotify_signup", State: signup}}
		}
		return r
	}
	reports := map[string]model.GeoReport{
		"de": report("2026-12-20T10:00:00Z", "de", model.GeoStateYes),
		"nl": report("2026-12-24T10:00:00Z", "nl", model.GeoStateYes),
		"ru": report("2026-12-24T10:00:00Z", "ru", model.GeoStateNo),
		"xx": report("2026-12-24T10:00:00Z", "", model.GeoStateUnknown),
	}
	return []geoServer{
		{exit: "nl", hosts: geoHosts("🇳🇱 NL"), report: reports["nl"]},
		{exit: "de", hosts: geoHosts("🇩🇪 DE 1", "🇩🇪 <DE 2>"), report: reports["de"]},
		{exit: "ru", hosts: geoHosts("🇷🇺 RU"), report: reports["ru"]},
		{exit: "xx", hosts: geoHosts("XX"), report: reports["xx"]},
	}, reports
}

func geoAt(t *testing.T, now string) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, now)
	if err != nil {
		t.Fatal(err)
	}
	geoNow = func() time.Time { return at }
	t.Cleanup(func() { geoNow = time.Now })
}

func geoTestCfg() model.GeoCheckConfig {
	c := &model.BotConfig{}
	c.NormalizeGeoCheck()
	return c.GeoCheck
}

func geoFind(t *testing.T, list []web.MiniGeoServiceDTO, id string) web.MiniGeoServiceDTO {
	t.Helper()
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("нет сервиса %s", id)
	return web.MiniGeoServiceDTO{}
}

// Spotify: страны по мнению самого сервиса, под ними серверы, отдельно — где он
// недоступен и где не проверен.
func TestGeoServiceByCountry(t *testing.T) {
	geoAt(t, "2026-12-22T10:00:00Z")
	servers, reports := geoSpotify()
	cfg := geoTestCfg()
	s := geoFind(t, newGeoBoard("ru", cfg, reports, servers).serviceList(), "spotify")
	if s.Works != 3 || s.Total != 5 || geoServiceLabel("ru", s) != "Spotify · 3 из 5" {
		t.Fatalf("итог: %d из %d", s.Works, s.Total)
	}
	const want = `🌍 <b>Spotify</b>
🕒 Проверено 20.12.2026

👉 Включите: <b>🇳🇱 NL</b>

🇩🇪 <b>Германия</b>
✅ 🇩🇪 DE 1
✅ 🇩🇪 &lt;DE 2&gt;

🇳🇱 <b>Нидерланды</b>
✅ 🇳🇱 NL

🚫 <b>Недоступно</b>
🚫 🇷🇺 RU 🇷🇺

❔ <b>Не удалось проверить</b>
❔ XX`
	if got := geoServiceText("ru", s); got != want {
		t.Fatalf("экран сервиса:\n%s", got)
	}

	// Доступ к Steam не проверяется: известна только страна.
	steam := geoFind(t, newGeoBoard("ru", cfg, reports, servers).serviceList(), "steam")
	if text := geoServiceText("ru", steam); geoServiceLabel("ru", steam) != "Steam" || !strings.Contains(text, "🇷🇺 <b>Россия</b>\n• 🇷🇺 RU") || strings.Contains(text, "✅") {
		t.Fatalf("Steam: %s", text)
	}

	cfg.View.Group, cfg.View.HideNo, cfg.View.HideUnknown = model.GeoGroupState, true, true
	s = geoFind(t, newGeoBoard("ru", cfg, reports, servers).serviceList(), "spotify")
	if got := geoServiceText("ru", s); !strings.HasSuffix(got, "✅ <b>Доступно</b>\n✅ 🇳🇱 NL 🇳🇱\n✅ 🇩🇪 DE 1 🇩🇪\n✅ 🇩🇪 &lt;DE 2&gt; 🇩🇪") {
		t.Fatalf("одним списком:\n%s", got)
	}

	// Скрытые строки отчёта не участвуют: остаётся только страна.
	cfg = geoTestCfg()
	cfg.Hidden = append(cfg.Hidden, "access:spotify_signup")
	if s := geoFind(t, newGeoBoard("ru", cfg, reports, servers).serviceList(), "spotify"); s.Checks || len(s.Groups) != 4 {
		t.Fatalf("без проверки доступа: %+v", s)
	}
}

func TestGeoMergeState(t *testing.T) {
	yes, no, part, unk := model.GeoStateYes, model.GeoStateNo, model.GeoStatePartial, model.GeoStateUnknown
	for _, tc := range []struct {
		in   []string
		want string
	}{{nil, unk}, {[]string{unk, unk}, unk}, {[]string{yes, unk}, yes}, {[]string{unk, no}, no}, {[]string{yes, no}, part}, {[]string{yes, yes, part}, part}, {[]string{no, no}, no}} {
		if got := geoMergeState(tc.in); got != tc.want {
			t.Errorf("%v → %q", tc.in, got)
		}
	}
	// Reddit без входа закрыт, но сам сервис работает.
	r := model.GeoReport{Blocks: map[string][]model.GeoItem{model.GeoBlockAccess: {{ID: "reddit_guest", State: no}}}}
	if got := geoCells(geoTestCfg(), r)["reddit"].state; got != part {
		t.Errorf("reddit: %q", got)
	}
}

// Серверов больше, чем помещается в сообщение: остаток назван числом.
func TestGeoServiceTextFits(t *testing.T) {
	servers, reports := geoSpotify()
	for range 300 {
		servers[0].hosts = append(servers[0].hosts, geoHosts(strings.Repeat("я", 30)+string(rune('а'+len(servers[0].hosts)%32))+strings.Repeat("ю", len(servers[0].hosts)/32))...)
	}
	text := geoServiceText("ru", geoFind(t, newGeoBoard("ru", geoTestCfg(), reports, servers).serviceList(), "spotify"))
	if n := len([]rune(text)); n > 4096 || !strings.Contains(text, "…и ещё: ") {
		t.Fatalf("длина %d", n)
	}
}

func TestSplitIcon(t *testing.T) {
	for _, tc := range [][3]string{{"🎧 Spotify", "🎧", "Spotify"}, {"Spotify", "", "Spotify"}, {"Amazon Prime Video", "", "Amazon Prime Video"}, {"🎧", "", "🎧"}, {"2 ГИС", "", "2 ГИС"}, {" ⚡️  Яндекс Музыка ", "⚡️", "Яндекс Музыка"}} {
		if icon, text := splitIcon(tc[0]); icon != tc[1] || text != tc[2] {
			t.Errorf("%q → %q %q", tc[0], icon, text)
		}
	}
}

// Прежние настройки получают оба вида, а порядок блоков — тот, в котором они
// показывались.
func TestGeoViewUpgrade(t *testing.T) {
	cfg, err := model.ConfigFromJSON([]byte(`{"geocheck":{"enabled":true,"days":3,"blocks":["services","country"],"init":true}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg.NormalizeGeoCheck()
	g := cfg.GeoCheck
	if !g.Valid() || !slices.Equal(g.View.Modes, model.GeoModes) || !slices.Equal(g.Blocks, []string{"country", "services"}) || g.Days != 3 {
		t.Fatalf("%+v", g)
	}
	// Подбор включается сам, только если все сервисы и так на виду. Прежняя сборка
	// забывает экраны, но не их коды в видах.
	for modes, tc := range map[string]struct{ blocks, want string }{
		`"servers"`:           {`"ai","access","services"`, "servers find"},
		`"servers","s1"`:      {`"ai"`, "servers"},
		`"find","s1","works"`: {`"ai","access","services"`, "find works"},
		`"s1"`:                {`"ai"`, "services"},
	} {
		old, err := model.ConfigFromJSON([]byte(`{"geocheck":{"enabled":true,"days":3,"init":true,"blocks":[` + tc.blocks + `],"view":{"group":"country","columns":2,"modes":[` + modes + `]}}}`))
		if err != nil {
			t.Fatal(err)
		}
		old.NormalizeGeoCheck()
		if got := strings.Join(old.GeoCheck.View.Modes, " "); got != tc.want || !old.GeoCheck.Valid() {
			t.Errorf("%s: %q", modes, got)
		}
	}
	g.Blocks = []string{"services", "country"}
	cfg.GeoCheck = g
	cfg.NormalizeGeoCheck()
	if !slices.Equal(cfg.GeoCheck.Blocks, []string{"services", "country"}) {
		t.Fatal("свой порядок блоков сброшен")
	}
	for name, edit := range map[string]func(*model.GeoCheckConfig){
		"нет видов":        func(g *model.GeoCheckConfig) { g.View.Modes = nil },
		"вид дважды":       func(g *model.GeoCheckConfig) { g.View.Modes = []string{"services", "services"} },
		"экраны не заданы": func(g *model.GeoCheckConfig) { g.View.Screens = nil },
		"экран таблицы":    func(g *model.GeoCheckConfig) { g.View.Screens[0].ID = "table" },
		"экран без имени":  func(g *model.GeoCheckConfig) { g.View.Screens[1].ID = "s1" },
		"чужой выбор":      func(g *model.GeoCheckConfig) { g.View.Screens[0].Pick = []string{"x"} },
		"чужой вид":        func(g *model.GeoCheckConfig) { g.View.Modes = []string{"x"} },
		"блок дважды":      func(g *model.GeoCheckConfig) { g.Blocks = []string{"ai", "ai"} },
		"колонки":          func(g *model.GeoCheckConfig) { g.View.Columns = 9 },
		"цвет":             func(g *model.GeoCheckConfig) { g.View.ButtonStyle = "pink" },
		"иконка":           func(g *model.GeoCheckConfig) { g.View.ButtonIcon = "abc" },
		"сервис дважды":    func(g *model.GeoCheckConfig) { g.View.Services = []model.GeoServiceView{{ID: "a"}, {ID: "a"}} },
		"длинное название": func(g *model.GeoCheckConfig) { g.View.Names = map[string]string{"ai:x": strings.Repeat("я", 41)} },
		"перенос":          func(g *model.GeoCheckConfig) { g.View.Services = []model.GeoServiceView{{ID: "a", Name: "a\nb"}} },
	} {
		bad := cloneGeoCfg(g)
		edit(&bad)
		if bad.Valid() {
			t.Errorf("%s: принято", name)
		}
	}
}

// Всё, что админ настроил в боте, видно пользователю в чате и на страницах.
func TestGeoLookFromBot(t *testing.T) {
	a, fm, _ := geoApp(t)
	t.Cleanup(i18n.ResetOverrides)
	ctx := context.Background()
	a.geoOnce(ctx)
	tap := func(data string) {
		t.Helper()
		if len(data) > cbMaxLen {
			t.Fatalf("%q длиннее предела Telegram", data)
		}
		a.handleCallback(ctx, cb(100, data))
	}
	say := func(text string) { a.handleMessage(ctx, msgText(100, text)) }

	tap("menu:geo")
	if !hasCallback(fm, "gadm:look") {
		t.Fatal("нет входа в «Вид для пользователя»")
	}
	tap("gadm:look")
	for _, data := range []string{"gadm:scr", "gadm:group", "gadm:hide:no", "gadm:cols", "gadm:svcs:0", "gadm:blocks", "gadm:btn", "tx:geo:0"} {
		if !hasCallback(fm, data) {
			t.Errorf("нет кнопки %s", data)
		}
	}
	tap("gadm:cols")
	tap("gadm:hide:no")
	tap("gadm:hide:unknown")
	tap("gadm:group")
	if v := a.geoCfg().View; v.Columns != 3 || !v.HideNo || !v.HideUnknown || v.Group != model.GeoGroupState {
		t.Fatalf("вид: %+v", v)
	}

	// Сервис: своё название с эмодзи, первое место, скрытый сосед.
	tap("gadm:sv:spotify")
	tap("gadm:svn:spotify")
	say(strings.Repeat("я", 41))
	if a.geoCfg().View.Services != nil {
		t.Fatal("принято слишком длинное название")
	}
	say("🎧  Музыка <3")
	tap("gadm:svt:spotify")
	tap("gadm:svh:chatgpt")
	tap("gadm:svd:spotify")
	tap("gadm:svu:spotify")
	a.handleCallback(ctx, cb(geoUser, "geo:list"))
	first := fm.lastKB[3]
	if len(first) != 3 || first[0].Text != "🎧 Музыка <3 · 4 из 4" || hasCallback(fm, "geo:s:chatgpt") {
		t.Fatalf("сервисы: %v", kbLabels(fm.lastKB))
	}
	a.handleCallback(ctx, cb(geoUser, "geo:s:spotify"))
	if !strings.Contains(fm.last(), "<b>🎧 Музыка &lt;3</b>") || !hasCallback(fm, "geo:m:services") {
		t.Fatalf("экран: %s", fm.last())
	}
	dto := a.MiniGeo(ctx, geoUser)
	if s := dto.Services[0]; s.Icon != "🎧" || s.Name != "Музыка <3" || s.Count != "4 из 4" {
		t.Fatalf("страница: %+v", s)
	}

	// Строка отчёта и порядок блоков в виде «по серверам».
	tap("gadm:in:ai:claude_access")
	say("Клод")
	tap("gadm:bu:services")
	tap("gadm:scu:servers")
	a.handleCallback(ctx, cb(geoUser, "geo:list"))
	if !hasCallback(fm, "geo:v:"+geoDE) {
		t.Fatalf("первым открылся не тот вид: %v", kbLabels(fm.lastKB))
	}
	a.handleCallback(ctx, cb(geoUser, "geo:v:"+geoDE))
	text := fm.last()
	if !strings.Contains(text, "🚫 Клод — недоступно") || strings.Index(text, "Какую страну видят") > strings.Index(text, "Доступность сервисов") {
		t.Fatalf("сервер: %s", text)
	}
	tap("gadm:in:ai:claude_access")
	say("-")
	if len(a.geoCfg().View.Names) != 0 {
		t.Fatal("название не сброшено")
	}

	// Последний вид не выключить; выключенный не открыть.
	tap("gadm:scf:find")
	tap("gadm:scf:servers")
	tap("gadm:scf:services")
	if got := a.geoCfg().View.Modes; !slices.Equal(got, []string{"services"}) || !strings.Contains(fm.last(), "По сервисам") {
		t.Fatalf("виды: %v, экран: %s", got, fm.last())
	}
	a.handleCallback(ctx, cb(geoUser, "geo:v:"+geoDE))
	if !hasCallback(fm, "geo:s:spotify") || hasCallback(fm, "geo:m:servers") || len(a.MiniGeo(ctx, geoUser).Servers) != 0 {
		t.Fatalf("выключенный вид доступен: %v", kbLabels(fm.lastKB))
	}
	tap("gadm:svr")
	if a.geoCfg().View.Services != nil {
		t.Fatal("сервисы не сброшены")
	}

	// Без блоков, из которых складываются сервисы, раздела нет.
	for _, b := range []string{"ai", "access", "services"} {
		tap("gadm:b:" + b)
	}
	if a.geoShown(ctx) {
		t.Fatal("показан раздел, в котором пусто")
	}
	tap("gadm:scf:find")
	bare := a.geoCfg()
	bare.Blocks = nil
	if got := bare.ShownModes(); !slices.Equal(got, []string{"find"}) {
		t.Fatalf("экрану конструктора блоки не нужны: %v", got)
	}
	tap("gadm:scf:find")
	tap("gadm:scr")
	if !strings.Contains(fm.last(), "сейчас не показывается") {
		t.Fatalf("админ не предупреждён: %s", fm.last())
	}
	// Включённый снова блок встаёт на обычное место.
	for _, b := range []string{"services", "ai"} {
		tap("gadm:b:" + b)
	}
	if got := a.geoCfg().Blocks; !slices.Equal(got, []string{"country", "ai", "services"}) {
		t.Fatalf("блоки: %v", got)
	}
}

// Подпись, эмодзи, премиум-иконка и цвет кнопки раздела; тексты экрана.
func TestGeoButtonAndTexts(t *testing.T) {
	a, fm, _ := geoApp(t)
	t.Cleanup(i18n.ResetOverrides)
	ctx := context.Background()
	a.geoOnce(ctx)
	button := func() models.InlineKeyboardButton {
		t.Helper()
		a.showMySubs(ctx, geoUser)
		b, ok := geoBtn(fm, "geo:list")
		if !ok {
			t.Fatal("нет кнопки раздела")
		}
		return b
	}
	if b, sub := button(), a.MiniSubscription(ctx, geoUser); b.Text != "🌍 Сервисы и страны" || sub.GeoLabel != "Сервисы и страны" || sub.GeoIcon != "" {
		t.Fatalf("стандартная кнопка: %q %q %q", b.Text, sub.GeoLabel, sub.GeoIcon)
	}
	set := func(key, text string) {
		t.Helper()
		if _, err := a.AdminWebTextChange(ctx, key, "save", text, "ru", true); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	set("btn.geocheck", "🎧 Где что работает")
	set("geo.svc_country", "{страна} {флаг}")
	set("geo.i_yes", "🟢")
	set("geo.web_title", "Что где работает")
	set("geo.tab_servers", "Серверы")
	a.handleCallback(ctx, cb(100, "gadm:style"))
	if b, sub := button(), a.MiniSubscription(ctx, geoUser); b.Text != "🎧 Где что работает" || b.Style != "primary" || sub.GeoLabel != "Где что работает" || sub.GeoIcon != "🎧" {
		t.Fatalf("своя кнопка: %+v %q %q", b, sub.GeoLabel, sub.GeoIcon)
	}

	a.handleCallback(ctx, cb(100, "gadm:icon"))
	icon := msgText(100, "🎧")
	icon.Entities = []models.MessageEntity{{Type: models.MessageEntityTypeCustomEmoji, Length: 2, CustomEmojiID: "777"}}
	a.handleMessage(ctx, icon)
	if b := button(); b.IconCustomEmojiID != "777" || b.Text != "Где что работает" {
		t.Fatalf("премиум-иконка: %+v", b)
	}
	// Premium кончился: экран всё равно приходит, только без иконки.
	fm.failIcons = true
	if b := button(); b.IconCustomEmojiID != "" || b.Text != "Где что работает" {
		t.Fatalf("иконка отвергнута: %+v", b)
	}
	a.handleCallback(ctx, cb(100, "gadm:icon"))
	a.handleMessage(ctx, icon)
	if !strings.Contains(fm.last(), "Telegram") || a.getUI(100).adminInput != "geo_icon" {
		t.Fatalf("отвергнутая иконка принята: %s", fm.last())
	}
	fm.failIcons = false
	a.getUI(100).adminInput = ""
	a.iconsOff.Store(true)
	if b := button(); b.IconCustomEmojiID != "" || b.Text != "🎧 Где что работает" {
		t.Fatalf("иконки отключены: %+v", b)
	}
	a.iconsOff.Store(false)

	a.handleCallback(ctx, cb(geoUser, "geo:s:spotify"))
	if text := fm.last(); !strings.Contains(text, "Нидерланды 🇳🇱\n🟢 🇩🇪 Германия") {
		t.Fatalf("свои тексты: %s", text)
	}
	if dto := a.MiniGeo(ctx, geoUser); dto.Texts.Title != "Что где работает" || dto.Texts.TabServers != "Серверы" {
		t.Fatalf("тексты страницы: %+v", dto.Texts)
	}
	a.handleCallback(ctx, cb(100, "gadm:btn"))
	a.handleCallback(ctx, cb(100, "tx:k:btn.geocheck"))
	if !hasCallback(fm, "gadm:btn") {
		t.Fatalf("«Назад» из подписи ведёт не к кнопке: %v", kbLabels(fm.lastKB))
	}
	a.handleCallback(ctx, cb(100, "tx:geo:0"))
	if !hasCallback(fm, "tx:k:btn.geocheck") || !hasCallback(fm, "gadm:look") {
		t.Fatalf("тексты раздела: %v", kbLabels(fm.lastKB))
	}
	if items, total, lang := a.AdminWebGeoTexts(0); len(items) != 20 || total != len(geoTextKeys()) || lang != "ru" || items[0].Key != "btn.geocheck" {
		t.Fatalf("тексты в веб-админке: %d из %d", len(items), total)
	}
}

// Веб-админка: сервисы в своём порядке, предпросмотр, отказ в иконке.
func TestGeoLookFromWeb(t *testing.T) {
	a, fm, _ := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	g := a.geoCfg()
	g.View.ButtonIcon, fm.failIcons = "777", true
	if err := a.AdminWebSetGeoCheck(ctx, g); !errors.Is(err, model.ErrGeoIconRejected) || a.geoCfg().View.ButtonIcon != "" {
		t.Fatalf("отвергнутая иконка: %v", err)
	}
	fm.failIcons = false
	g.View.Services = []model.GeoServiceView{{ID: "spotify", Name: "Музыка"}, {ID: "gone", Hidden: true}, {ID: "claude", Hidden: true}}
	if err := a.AdminWebSetGeoCheck(ctx, g); err != nil {
		t.Fatal(err)
	}
	d := a.AdminWebGeoCheck(ctx)
	if d.Services[0] != (model.AdminGeoItem{ID: "spotify", Name: "Spotify"}) || d.Services[1].ID != "claude" {
		t.Fatalf("сервисы: %+v", d.Services)
	}
	p, err := a.AdminWebGeoPreview(ctx)
	if err != nil || p.Page.Services[0].Name != "Музыка" || len(p.Page.Servers) != 3 || p.Button == "" {
		t.Fatalf("предпросмотр: %v %+v", err, p)
	}
	// Правка из бота не теряет сервис, которого сейчас нет в отчётах.
	a.handleCallback(ctx, cb(100, "gadm:svh:spotify"))
	if !slices.Contains(a.geoCfg().View.Services, model.GeoServiceView{ID: "gone", Hidden: true}) {
		t.Fatalf("сервис потерян: %+v", a.geoCfg().View.Services)
	}
}
