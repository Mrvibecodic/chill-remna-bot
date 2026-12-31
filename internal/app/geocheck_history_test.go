package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

const (
	signupYes = `"Spotify signup", "kind": "availability", "ipv4": {"value": "yes"}`
	signupNo  = `"Spotify signup", "kind": "availability", "ipv4": {"value": "no"}`
)

// geoClock — часы геочека, которые идут только по команде.
func geoClock(t *testing.T) (tick func(time.Duration)) {
	t.Helper()
	at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	geoNow = func() time.Time { return at }
	t.Cleanup(func() { geoNow = time.Now })
	return func(d time.Duration) { at = at.Add(d) }
}

// edit меняет в отчёте, который отдают ноды, old на now.
func (p *geoPanel) edit(t *testing.T, old, now string) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !strings.Contains(p.report, old) {
		t.Fatalf("в отчёте нет %s", old)
	}
	p.report = strings.Replace(p.report, old, now, 1)
}

// move меняет в отчёте страну у строк ids с NL на DE.
func (p *geoPanel) move(ids ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, id := range ids {
		i := strings.Index(p.report, `"id": "`+id+`", `)
		p.report = p.report[:i] + strings.Replace(p.report[i:], `"NL"`, `"DE"`, 1)
	}
}

// geoForce — проверить все ноды, не рассылая уведомлений.
func geoForce(a *App) {
	a.geo.mu.Lock()
	a.geo.forced = true
	a.geo.mu.Unlock()
	a.geoPass(context.Background())
}

func geoHistoryOf(t *testing.T, a *App, node string) []model.AdminGeoPoint {
	t.Helper()
	d, err := a.AdminWebGeoReputation(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range d.Nodes {
		if n.UUID == node {
			return n.Points
		}
	}
	return nil
}

func TestGeoFold(t *testing.T) {
	const claude, netflix, signup, country = "ai:claude_access", "access:netflix_access", "access:spotify_signup", "services:spotify"
	point := func(at, item, change string) model.GeoPoint {
		return model.GeoPoint{NodeUUID: "a", CheckedAt: at, Changes: []model.GeoChange{geoDiffs("a " + item + " " + change)["a"][item]}}
	}
	points := []model.GeoPoint{
		point("1", claude, "yes>no"), point("2", claude, "no>yes"),
		point("1", country, "de>nl"), point("2", country, "nl>fr"), point("2", signup, "yes>no"),
		point("1", "ai:gemini_access", "yes>no"), point("2", "ai:gemini_access", "de>nl"),
		point("1", netflix, "yes>partial"), point("2", netflix, "partial>no"),
	}
	for _, tc := range []struct {
		name, want string
		seen       map[string]string
	}{
		{"сложенное", "access:netflix_access yes>no; access:spotify_signup yes>no; services:spotify de>fr", map[string]string{"claude": "", "spotify": "", "netflix": ""}},
		{"у каждого источника своя метка", "access:netflix_access partial>no; ai:claude_access no>yes", map[string]string{"claude": "1", "spotify": "2", "netflix": "1"}},
		{"доступ и страна одной строки", "ai:gemini_access yesde>nonl", map[string]string{"gemini": ""}},
		{"только то, за чем следит", "", map[string]string{"steam": ""}},
	} {
		var out []string
		for id, x := range geoFold(points, tc.seen)["a"] {
			out = append(out, id+" "+x.Was.State+x.Was.Country+">"+x.Now.State+x.Now.Country)
		}
		slices.Sort(out)
		if got := strings.Join(out, "; "); got != tc.want {
			t.Errorf("%s: %s", tc.name, got)
		}
	}
}

// Обновление бота: истории ещё нет, есть отчёт прежней сборки. Он становится
// первой точкой, и новая проверка сравнивается с ним.
func TestGeoHistoryStart(t *testing.T) {
	a, _, p := geoApp(t)
	ctx := context.Background()
	tick := geoClock(t)
	st, _ := a.geoStore()
	old := &model.GeoReport{NodeUUID: geoDE, CheckedAt: "2026-12-17T10:00:00Z", Blocks: map[string][]model.GeoItem{
		model.GeoBlockAccess:     {{ID: "spotify_signup", State: gNo}},
		model.GeoBlockReputation: {{ID: "type", Value: "residential"}, {ID: "risk", Percent: 70}, {ID: "flags", Value: "vpn,tor"}},
	}}
	if err := st.SaveGeoReport(ctx, old); err != nil {
		t.Fatal(err)
	}
	// Точки ещё нет — показывается сам отчёт.
	if got := geoHistoryOf(t, a, geoDE); len(got) != 1 || got[0].Type != "домашний" || got[0].Level != model.GeoRiskHigh || got[0].Was != nil || got[0].IP != "" {
		t.Fatalf("до первой точки: %+v", got)
	}
	geoForce(a)
	got := geoHistoryOf(t, a, geoDE)
	if len(got) != 2 || got[1].CheckedAt != old.CheckedAt || got[1].Risk != 70 || len(got[1].Changes) != 0 {
		t.Fatalf("первая точка — прошлый отчёт: %+v", got)
	}
	// Прежний адрес неизвестен — он не «сменился».
	want := `{"ip":"198.51.100.34","type":"домашний","risk":70,"level":"high","added":[],"removed":["VPN","Tor"]}`
	if was, _ := json.Marshal(got[0].Was); string(was) != want || got[0].Type != "дата-центр" || got[0].Risk != 13 || got[0].Level != model.GeoRiskLow {
		t.Fatalf("сравнение: %s %+v", was, got[0])
	}
	if len(got[0].Changes) != 1 || got[0].Changes[0] != (model.AdminGeoChange{Source: "Регистрация в Spotify", Was: "недоступно", Now: "работает"}) {
		t.Fatalf("изменения: %+v", got[0].Changes)
	}
	if got := geoHistoryOf(t, a, geoNL); len(got) != 1 || got[0].Was != nil {
		t.Fatalf("нода без прошлого отчёта: %+v", got)
	}

	// Адрес сменился, а репутацию узнать не удалось; затем она прежняя.
	tick(time.Hour)
	p.edit(t, `"ipv4": "198.51.100.34"`, `"ipv4": "203.0.113.7"`)
	p.edit(t, `"type": "Hosting"`, `"error": "timeout", "type": "Hosting"`)
	geoForce(a)
	if got := geoHistoryOf(t, a, geoDE)[0]; got.IP != "203.0.113.7" || got.Level != "" || got.Was == nil || got.Was.IP != "198.51.100.34" || got.Was.Type != got.Type || got.Was.Risk != got.Risk {
		t.Fatalf("без репутации: %+v %+v", got, got.Was)
	}
	tick(time.Hour)
	p.edit(t, `"error": "timeout", `, "")
	geoForce(a)
	if got := geoHistoryOf(t, a, geoDE)[0]; got.Was != nil || got.Risk != 13 {
		t.Fatalf("репутация вернулась прежней: %+v %+v", got, got.Was)
	}
}

// Проверка без адреса: сравнивается с последним известным.
func TestGeoReputationGap(t *testing.T) {
	got := geoReputation("ru", nil, []model.GeoPoint{{CheckedAt: "3", IP: "b", Type: "hosting"}, {CheckedAt: "2"}, {CheckedAt: "1", IP: "a", Type: "residential"}})
	if got[0].Was == nil || got[0].Was.IP != "a" || got[0].Was.Type != "домашний" || got[1].Was != nil {
		t.Fatalf("%+v %+v", got[0].Was, got[1].Was)
	}
}

// Ответ администратору не зависит от показа пользователю, а пользователю адрес
// ноды не попадает.
func TestGeoReputation(t *testing.T) {
	a, _, p := geoApp(t)
	ctx := context.Background()
	tick := geoClock(t)
	a.botCfg.GeoCheck.Blocks = []string{model.GeoBlockCountry}
	a.botCfg.GeoCheck.Hidden = []string{"services:spotify", "access:spotify_signup", "geoip:maxmind", "reputation:risk"}
	if got := geoHistoryOf(t, a, geoDE); got != nil {
		t.Fatalf("до проверок: %+v", got)
	}
	geoForce(a)
	tick(time.Hour)
	p.edit(t, signupYes, signupNo)
	p.edit(t, `"risk": 13`, `"risk": 55`)
	p.edit(t, `"vpn": false`, `"vpn": true`)
	p.move("spotify", "maxmind")
	geoForce(a)

	// Мини-апп и кабинет: адреса ноды в данных нет.
	page, _ := json.Marshal(a.MiniGeo(ctx, geoUser))
	if !strings.Contains(string(page), geoDE) || strings.Contains(string(page), "198.51.100") {
		t.Fatalf("страница пользователя: %s", page)
	}

	a.botCfg.GeoCheck.Enabled = false
	d, err := a.AdminWebGeoReputation(ctx)
	if err != nil || len(d.Nodes) != 3 || d.Nodes[0].Name != "de-1" {
		t.Fatalf("ноды: %+v %v", d, err)
	}
	const want = `[{"checked_at":"2026-12-24T11:00:00Z","ip":"198.51.100.34","type":"дата-центр","risk":55,"level":"medium","flags":["VPN"],` +
		`"was":{"ip":"198.51.100.34","type":"дата-центр","risk":13,"level":"low","added":["VPN"],"removed":[]},` +
		`"changes":[{"source":"Регистрация в Spotify","was":"работает","now":"недоступно"},{"source":"maxmind.com","was":"🇳🇱 Нидерланды","now":"🇩🇪 Германия"},{"source":"Spotify","was":"🇳🇱 Нидерланды","now":"🇩🇪 Германия"}]},` +
		`{"checked_at":"2026-12-24T10:00:00Z","ip":"198.51.100.34","type":"дата-центр","risk":13,"level":"low","flags":[],"changes":[]}]`
	if got, _ := json.Marshal(d.Nodes[0].Points); string(got) != want {
		t.Fatalf("история:\n%s", got)
	}
	if en, err := a.AdminWebGeoReputation(i18n.WithLanguage(ctx, "en")); err != nil || en.Nodes[0].Points[0].Type != "data center" || !strings.Contains(en.Nodes[0].Points[0].Changes[1].Now, "Germany") {
		t.Fatalf("английский: %+v %v", en, err)
	}

	// Предел точек; у самой старой из показанных сравнение не теряется.
	st, _ := a.geoStore()
	for i := range 70 {
		risk := i
		at := geoNow().Add(time.Duration(i+1) * time.Hour).Format(time.RFC3339)
		if err := st.SaveGeoReport(ctx, &model.GeoReport{NodeUUID: geoDE, CheckedAt: at}, model.GeoPoint{NodeUUID: geoDE, CheckedAt: at, Risk: &risk}); err != nil {
			t.Fatal(err)
		}
	}
	if got := geoHistoryOf(t, a, geoDE); len(got) != 60 || got[0].Risk != 69 || got[59].Was == nil || got[59].Was.Risk != got[59].Risk-1 {
		t.Fatalf("предел: %d", len(got))
	}
}

// Один порог на бота и веб-админку.
func TestGeoRiskLevel(t *testing.T) {
	for risk, want := range map[int]string{0: "low", 33: "low", 34: "medium", 67: "medium", 68: "high", 100: "high"} {
		r := model.GeoReport{Blocks: map[string][]model.GeoItem{model.GeoBlockReputation: {{ID: "risk", Percent: risk}}}}
		if got := geoRiskLevel(&risk); got != want || []string{"low", "medium", "high"}[geoRisk(r)] != want {
			t.Errorf("%d: %s", risk, got)
		}
	}
}

// Бот перезапустили между проверкой и рассылкой: сообщение не потеряно и приходит
// один раз. Давние изменения не рассылаются.
func TestGeoNotifyAfterRestart(t *testing.T) {
	a, fm, p := geoApp(t)
	ctx := context.Background()
	tick := geoClock(t)
	a.geoOnce(ctx)
	a.handleCallback(ctx, cb(geoUser, "geo:w:spotify"))
	restart := func() string {
		before := len(fm.texts)
		a.geo.mu.Lock()
		a.geo.topo, a.geo.reports = nil, nil
		a.geo.mu.Unlock()
		a.geoOnce(ctx)
		return strings.Join(fm.texts[before:], "\n---\n")
	}
	tick(time.Hour)
	p.edit(t, signupYes, signupNo)
	geoForce(a)
	tick(47 * time.Hour)
	if got := restart(); strings.Count(got, "🔔") != 1 || !strings.Contains(got, "<b>Spotify</b> больше не работает") {
		t.Fatalf("после перезапуска: %q", got)
	}
	if got := restart(); got != "" {
		t.Fatalf("дважды: %q", got)
	}

	// Пропал и вернулся до рассылки — сообщать не о чем.
	tick(time.Hour)
	p.edit(t, signupNo, signupYes)
	geoForce(a)
	tick(time.Hour)
	p.edit(t, signupYes, signupNo)
	geoForce(a)
	if got := restart(); got != "" {
		t.Fatalf("ничего не изменилось: %q", got)
	}

	tick(time.Hour)
	p.edit(t, signupNo, signupYes)
	geoForce(a)
	tick(49 * time.Hour)
	st, _ := a.geoStore()
	if got := restart(); got != "" {
		t.Fatalf("давнее изменение: %q", got)
	}
	if points, err := st.UnsentGeoPoints(ctx); err != nil || len(points) != 0 {
		t.Fatalf("осталось к рассылке: %+v %v", points, err)
	}

	// Уведомления выключены: изменения помечаются, а не копятся до включения.
	tick(time.Hour)
	p.edit(t, signupYes, signupNo)
	geoForce(a)
	a.botCfg.GeoCheck.View.HideWatch = true
	off := restart()
	a.botCfg.GeoCheck.View.HideWatch = false
	if got := off + restart(); got != "" {
		t.Fatalf("при выключенных уведомлениях: %q", got)
	}
}

// Панель ответила не про всех: сообщение получают остальные, а этим — позже, и
// никому не дважды.
func TestGeoNotifyPanelFails(t *testing.T) {
	a, fm, p := geoApp(t)
	ctx := context.Background()
	tick := geoClock(t)
	// down — для кого панель сейчас не отвечает.
	down := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, id, ok := strings.Cut(r.URL.Path, "/by-telegram-id/")
		if !ok {
			p.ServeHTTP(w, r)
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if down[id] {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"response":[` + strings.ReplaceAll(p.user, "555", id) + `]}`))
	}))
	t.Cleanup(srv.Close)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "t"})
	a.geoOnce(ctx)
	st, _ := a.geoStore()
	users := []int64{geoUser, 556, 557}
	for _, id := range users {
		if err := a.store.UpsertUser(ctx, id); err != nil {
			t.Fatal(err)
		}
		if err := st.SetGeoWatch(ctx, id, "spotify", true, ""); err != nil {
			t.Fatal(err)
		}
	}
	setDown := func(ids ...string) {
		p.mu.Lock()
		defer p.mu.Unlock()
		clear(down)
		for _, id := range ids {
			down[id] = true
		}
	}
	mail := func() int {
		before := len(fm.texts)
		a.geoOnce(ctx)
		return strings.Count(strings.Join(fm.texts[before:], ""), "🔔")
	}
	tick(time.Hour)
	p.edit(t, signupYes, signupNo)
	geoForce(a)
	setDown("556")
	if got := []int{mail(), mail()}; !slices.Equal(got, []int{2, 0}) {
		t.Fatalf("без одного: %v", got)
	}
	// Отметку сняли и поставили, пока рассылка не закончена: о прежнем не пишем.
	a.flipGeoWatch(ctx, 557, "spotify")
	a.flipGeoWatch(ctx, 557, "spotify")
	setDown()
	if got := []int{mail(), mail()}; !slices.Equal(got, []int{1, 0}) {
		t.Fatalf("панель ответила: %v", got)
	}
	// Не отвечает никому — рассылка ждёт, но не дольше двух суток.
	p.edit(t, signupNo, signupYes)
	tick(time.Hour)
	geoForce(a)
	setDown("555", "556", "557")
	if got := mail(); got != 0 {
		t.Fatalf("панель молчит: %d", got)
	}
	if points, _ := st.UnsentGeoPoints(ctx); len(points) == 0 {
		t.Fatal("неразосланное помечено разосланным")
	}
	tick(49 * time.Hour)
	setDown()
	if got := mail(); got != 0 {
		t.Fatalf("давнее: %d", got)
	}
}

// Смена страны у сервиса и геобазы — одним сообщением.
func TestGeoNotifyCountries(t *testing.T) {
	a, fm, p := geoApp(t)
	ctx := context.Background()
	tick := geoClock(t)
	a.botCfg.GeoCheck.View.Modes = []string{model.GeoModeServices, model.GeoScreenBases}
	a.geoOnce(ctx)
	for _, id := range []string{"steam", "geoip:maxmind"} {
		if r := a.MiniGeoWatch(ctx, geoUser, id, true); !r.OK {
			t.Fatalf("%s: %+v", id, r)
		}
	}
	p.move("steam", "maxmind")
	tick(time.Hour)
	geoForce(a)
	before := len(fm.texts)
	a.geoOnce(ctx)
	servers := "🇩🇪 Германия, 🇳🇱 Нидерланды, 🇷🇺 → 🇩🇪 Мост &lt;1&gt; +1"
	want := "🔔 <b>Изменения в ваших сервисах</b>"
	for _, name := range []string{"Steam", "maxmind.com"} {
		want += fmt.Sprintf("\n\n🌍 <b>%s</b>: сменилась страна — %s: 🇳🇱 Нидерланды → 🇩🇪 Германия", name, servers)
	}
	if got := fm.texts[before:]; len(got) != 1 || got[0] != want {
		t.Fatalf("уведомление:\n%s", strings.Join(got, "\n---\n"))
	}
}
