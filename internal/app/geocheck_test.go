package app

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"remnabot/internal/model"
	"remnabot/internal/remnawave"
)

const (
	geoDE     = "de000000-0000-4000-8000-000000000001"
	geoNL     = "a1000000-0000-4000-8000-000000000002"
	geoRU     = "b2000000-0000-4000-8000-000000000003"
	geoOff    = "c3000000-0000-4000-8000-000000000004"
	geoUser   = int64(555)
	geoActive = `"status":"ACTIVE","expireAt":"2030-01-01T00:00:00.000Z"`
)

// geoPanel — панель с тремя рабочими нодами: DE, NL и мост RU, у которого
// инбаунд ru-de выходит через DE, а ru-nl — через NL.
type geoPanel struct {
	mu     sync.Mutex
	starts []string
	// reply — ответ на опрос результата; пусто — отчёт из testdata.
	reply  map[string]string
	refuse int
	user   string
	// deAddr — адрес хоста «Германия».
	deAddr string
	report string
}

func (p *geoPanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	path := r.URL.Path
	switch {
	case path == "/api/nodes":
		node := func(id, name, cc, addr, off, inbounds string) string {
			return `{"uuid":"` + id + `","name":"` + name + `","countryCode":"` + cc + `","address":"` + addr + `","isDisabled":` + off +
				`,"isConnected":true,"configProfile":{"activeInbounds":[` + inbounds + `]}}`
		}
		_, _ = w.Write([]byte(`{"response":[` + strings.Join([]string{
			node(geoDE, "de-1", "DE", "de.example.com", "false", `{"uuid":"ib-main","tag":"VLESS"}`),
			node(geoNL, "nl-1", "NL", "nl.example.com", "false", `{"uuid":"ib-main","tag":"VLESS"}`),
			node(geoRU, "ru-bridge", "RU", "ru.example.com", "false", `{"uuid":"ib-ru-de","tag":"RU-DE"},{"uuid":"ib-ru-nl","tag":"RU-NL"}`),
			node(geoOff, "old", "FI", "fi.example.com", "true", `{"uuid":"ib-main","tag":"VLESS"}`),
		}, ",") + `]}`))
	case path == "/api/internal-squads":
		_, _ = w.Write([]byte(`{"response":{"internalSquads":[
			{"uuid":"sq-all","name":"All","info":{"inboundsCount":3},"inbounds":[{"uuid":"ib-main"},{"uuid":"ib-ru-de"},{"uuid":"ib-ru-nl"}]},
			{"uuid":"sq-de","name":"DE","info":{"inboundsCount":1},"inbounds":[{"uuid":"ib-main"}]}]}}`))
	case path == "/api/hosts":
		host := func(remark, inbound, addr, squads string) string {
			return `{"remark":"` + remark + `","address":"` + addr + `","nodes":[],"inbound":{"configProfileInboundUuid":"` + inbound + `"},"internalSquads":` + squads + `}`
		}
		all := `{"mode":"EXCLUDE","squads":[]}`
		_, _ = w.Write([]byte(`{"response":[` + strings.Join([]string{
			host("Осталось: {{DAYS_LEFT}}", "ib-main", "0.0.0.0", all),
			host("🇩🇪 Германия", "ib-main", p.deAddr, all),
			host("🇳🇱 Нидерланды", "ib-main", "nl.example.com", `{"mode":"EXCLUDE","squads":["sq-de"]}`),
			host("🇷🇺 → 🇩🇪 Мост <1>", "ib-ru-de", "ru.example.com", all),
			host("🇷🇺 → 🇳🇱 Мост", "ib-ru-nl", "ru.example.com", all),
		}, ",") + `]}`))
	case strings.HasPrefix(path, "/api/connections/geocheck/") && r.Method == http.MethodPost:
		if p.refuse != 0 {
			p.starts = append(p.starts, "refused")
			w.WriteHeader(p.refuse)
			_, _ = w.Write([]byte(`{"message":"Forbidden"}`))
			return
		}
		id := strings.TrimPrefix(path, "/api/connections/geocheck/")
		p.starts = append(p.starts, id)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"response":{"jobId":"` + id + `"}}`))
	case strings.HasPrefix(path, "/api/connections/geocheck/"):
		if body := p.reply[strings.TrimPrefix(path, "/api/connections/geocheck/")]; body != "" {
			_, _ = w.Write([]byte(body))
			return
		}
		_, _ = w.Write([]byte(`{"response":{"isCompleted":true,"isFailed":false,"result":{"success":true,"image":null,"message":null,"rawReport":` + p.report + `}}}`))
	case strings.Contains(path, "/by-telegram-id/"):
		_, _ = w.Write([]byte(`{"response":[` + p.user + `]}`))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (p *geoPanel) started() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := slices.Sorted(slices.Values(p.starts))
	p.starts = nil
	return out
}

func (p *geoPanel) setUser(state, squad string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.user = `{"uuid":"u1","tag":"CHILLBOT","username":"tg_555","telegramId":555,"subscriptionUrl":"https://sub.example.com/x",` + state +
		`,"activeInternalSquads":[{"uuid":"` + squad + `","name":"x"}]}`
}

func geoApp(t *testing.T) (*App, *fakeMsg, *geoPanel) {
	t.Helper()
	raw, err := os.ReadFile("../remnawave/testdata/geocheck.json")
	if err != nil {
		t.Fatal(err)
	}
	p := &geoPanel{deAddr: "de.example.com", report: string(raw), reply: map[string]string{}}
	p.setUser(geoActive, "sq-all")
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	a, fm, st := bkTestApp(t)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: srv.URL, APIToken: "t"})
	a.botCfg.NormalizeGeoCheck()
	a.botCfg.GeoCheck.Enabled = true
	a.geo.poll = time.Millisecond
	if err := st.UpsertUser(context.Background(), geoUser); err != nil {
		t.Fatal(err)
	}
	return a, fm, p
}

func geoServerNames(servers []geoServer) map[string][]string {
	out := map[string][]string{}
	for _, s := range servers {
		out[s.exit] = s.names()
	}
	return out
}

// Проход проверяет включённые ноды, следующий — только те, чей срок подошёл.
func TestGeoCheckSchedule(t *testing.T) {
	a, _, p := geoApp(t)
	ctx := context.Background()
	all := slices.Sorted(slices.Values([]string{geoDE, geoNL, geoRU}))

	a.botCfg.GeoCheck.Enabled = false
	a.geoOnce(ctx)
	if got := p.started(); len(got) != 0 {
		t.Fatalf("выключенный раздел проверяет ноды: %v", got)
	}
	a.botCfg.GeoCheck.Enabled = true
	a.geoOnce(ctx)
	if got := p.started(); !slices.Equal(got, all) {
		t.Fatalf("первый проход: %v", got)
	}
	a.geoOnce(ctx)
	if got := p.started(); len(got) != 0 {
		t.Fatalf("срок не подошёл, а проверка пошла: %v", got)
	}
	a.geoCheckNow()
	a.geoOnce(ctx)
	if got := p.started(); !slices.Equal(got, all) {
		t.Fatalf("«Проверить сейчас»: %v", got)
	}

	now := time.Now().UTC()
	ago := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	for _, tc := range []struct {
		name string
		r    model.GeoReport
		want bool
	}{
		{"не проверялась", model.GeoReport{}, true},
		{"шесть дней", model.GeoReport{CheckedAt: ago(6 * 24 * time.Hour)}, false},
		{"неделя", model.GeoReport{CheckedAt: ago(7*24*time.Hour + time.Minute)}, true},
		{"сбой только что", model.GeoReport{CheckedAt: ago(30 * 24 * time.Hour), TriedAt: ago(10 * time.Minute), Error: "x"}, false},
		{"сбой два часа назад", model.GeoReport{CheckedAt: ago(8 * 24 * time.Hour), TriedAt: ago(2 * time.Hour), Error: "x"}, true},
	} {
		if got := geoDue(tc.r, 7, now); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

// Сбой проверки не стирает прежний отчёт, а отказ в правах не повторяется на
// каждой ноде и виден админу.
func TestGeoCheckFailureKeepsReport(t *testing.T) {
	a, _, p := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	p.mu.Lock()
	p.reply[geoDE] = `{"response":{"isCompleted":true,"isFailed":false,"result":{"success":false,"image":null,"rawReport":null,"message":"boom"}}}`
	p.mu.Unlock()
	a.geoCheckNow()
	a.geoOnce(ctx)
	r := a.geoReports(ctx)[geoDE]
	if r.Error != "boom" || r.CheckedAt == "" || len(r.Blocks) == 0 {
		t.Fatalf("отчёт после сбоя: %+v", r)
	}
	if r := a.geoReports(ctx)[geoNL]; r.Error != "" {
		t.Fatalf("чужой сбой: %+v", r)
	}

	p.mu.Lock()
	p.refuse = http.StatusForbidden
	p.mu.Unlock()
	a.geoCheckNow()
	a.geoOnce(ctx)
	for _, n := range a.AdminWebGeoCheck(ctx).Nodes {
		if !n.Disabled && !strings.Contains(n.Error, "connections:geocheck") {
			t.Errorf("%s: сбой не показан: %q", n.Name, n.Error)
		}
	}
}

// Пользователь видит серверы своих сквадов; мост показывает отчёт выходной
// ноды — отдельно для каждого инбаунда.
func TestGeoServersFollowSquadsAndExits(t *testing.T) {
	a, _, p := geoApp(t)
	ctx := context.Background()
	a.geoOnce(ctx)
	servers := func() map[string][]string {
		t.Helper()
		list, ok, err := a.geoUserServers(ctx, geoUser)
		if err != nil || !ok {
			t.Fatalf("серверы: ok=%v err=%v", ok, err)
		}
		return geoServerNames(list)
	}
	equal := func(step string, want map[string][]string) {
		t.Helper()
		if got := servers(); !maps.EqualFunc(got, want, slices.Equal[[]string]) {
			t.Fatalf("%s: %v, ожидалось %v", step, got, want)
		}
	}
	const bridgeDE, bridgeNL = "🇷🇺 → 🇩🇪 Мост <1>", "🇷🇺 → 🇳🇱 Мост"
	equal("без настройки моста", map[string][]string{geoDE: {"🇩🇪 Германия"}, geoNL: {"🇳🇱 Нидерланды"}, geoRU: {bridgeDE, bridgeNL}})

	set := func(exits map[string]string) {
		t.Helper()
		g := a.geoCfg()
		g.Exits = exits
		if err := a.AdminWebSetGeoCheck(ctx, g); err != nil {
			t.Fatal(err)
		}
	}
	set(map[string]string{geoRU: geoDE, geoRU + "/ib-ru-nl": geoNL})
	equal("выходы по инбаундам", map[string][]string{geoDE: {"🇩🇪 Германия", bridgeDE}, geoNL: {"🇳🇱 Нидерланды", bridgeNL}})
	// Сам мост проверять больше незачем.
	p.started()
	a.geoCheckNow()
	a.geoOnce(ctx)
	if got := p.started(); slices.Contains(got, geoRU) || len(got) != 2 {
		t.Fatalf("проверены %v", got)
	}

	set(map[string]string{geoRU: model.GeoExitHide})
	equal("мост скрыт", map[string][]string{geoDE: {"🇩🇪 Германия"}, geoNL: {"🇳🇱 Нидерланды"}})
	set(map[string]string{geoRU: model.GeoExitHide, geoRU + "/ib-ru-nl": model.GeoExitSelf})
	equal("скрыт один инбаунд", map[string][]string{geoDE: {"🇩🇪 Германия"}, geoNL: {"🇳🇱 Нидерланды"}, geoRU: {bridgeNL}})

	// Инбаунд ib-main есть и на DE, и на NL, но хост NL этому скваду закрыт.
	set(nil)
	p.setUser(geoActive, "sq-de")
	equal("сквад только с DE", map[string][]string{geoDE: {"🇩🇪 Германия"}})

	g := a.geoCfg()
	g.Exits = map[string]string{geoRU: "нет такой ноды"}
	if a.AdminWebSetGeoCheck(ctx, g) == nil {
		t.Fatal("сохранён выход через неизвестную ноду")
	}
}

func TestGeoHostNodes(t *testing.T) {
	ib := []remnawave.NodeInbound{{UUID: "ib"}}
	topo := &geoTopo{
		nodes: []remnawave.Node{
			{UUID: "a", Address: "a.example.com", IPs: []string{"198.51.100.1"}, Inbounds: append([]remnawave.NodeInbound{{UUID: "one"}}, ib...)},
			{UUID: "b", Address: "198.51.100.2", Inbounds: ib},
			{UUID: "off", Address: "c.example.com", Inbounds: ib, Disabled: true},
			{UUID: "other", Address: "d.example.com", Inbounds: []remnawave.NodeInbound{{UUID: "x"}}},
		},
		ips: map[string][]string{"de.example.com": {"198.51.100.1"}, "both.example.com": {"198.51.100.2", "198.51.100.1"}, "cdn.example.com": {"203.0.113.9"}, "a.wild.example.com": {"198.51.100.2"}},
	}
	for _, tc := range []struct {
		name string
		h    remnawave.Host
		want []string
		ok   bool
	}{
		{"отметка в панели", remnawave.Host{InboundUUID: "ib", Address: "a.example.com", Nodes: []string{"b"}}, []string{"b"}, true},
		{"отмечена нода без инбаунда", remnawave.Host{InboundUUID: "ib", Address: "a.example.com", Nodes: []string{"other"}}, []string{"a"}, true},
		{"адреса через запятую", remnawave.Host{InboundUUID: "ib", Address: "z.example.com, A.example.com"}, []string{"a"}, true},
		{"домен хоста, IP ноды", remnawave.Host{InboundUUID: "ib", Address: "de.example.com"}, []string{"a"}, true},
		{"звёздочка в домене", remnawave.Host{InboundUUID: "ib", Address: "*.wild.example.com"}, []string{"b"}, true},
		{"домен на две ноды", remnawave.Host{InboundUUID: "ib", Address: "both.example.com"}, []string{"a", "b"}, true},
		{"адрес CDN", remnawave.Host{InboundUUID: "ib", Address: "cdn.example.com"}, []string{"a", "b"}, false},
		{"адрес CDN, нода одна", remnawave.Host{InboundUUID: "one", Address: "cdn.example.com"}, []string{"a"}, true},
	} {
		nodes, ok := topo.hostNodes(tc.h)
		var got []string
		for _, n := range nodes {
			got = append(got, n.UUID)
		}
		if ok != tc.ok || !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v %v, ожидалось %v %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
	// Ноду не определить, но выход у всех один — сомнений нет.
	cdn := remnawave.Host{InboundUUID: "ib", Address: "cdn.example.com"}
	if exits, ok := geoHostExits(model.GeoCheckConfig{Exits: map[string]string{"b": "a"}}, topo, cdn); !ok || !slices.Equal(exits, []string{"a"}) {
		t.Errorf("общий выход: %v %v", exits, ok)
	}
	if exits, ok := geoHostExits(model.GeoCheckConfig{Exits: map[string]string{"b": model.GeoExitHide}}, topo, cdn); ok {
		t.Errorf("одна из нод скрыта: %v", exits)
	}

	for _, tc := range []struct{ remark, addr, want string }{
		{"🇩🇪 Германия", "de.example.com", "🇩🇪 Германия"},
		{"Осталось: {{DAYS_LEFT}}", "de.example.com", ""},
		{"🇩🇪 {{USERNAME}} Германия", "de.example.com", "🇩🇪 Германия"},
		{"⬇️ Обновите подписку", "0.0.0.0", ""},
		{"Поддержка", "127.0.0.1", ""},
	} {
		if got := geoHostName(remnawave.Host{Remark: tc.remark, Address: tc.addr}); got != tc.want {
			t.Errorf("%q → %q, ожидалось %q", tc.remark, got, tc.want)
		}
	}
	if got := geoTitle(strings.Split(strings.Repeat("я ", 11)+"я", " "), geoTitleNames); got != "я, я, я, я, я, я, я, я +4" {
		t.Errorf("заголовок: %q", got)
	}
}

// Окно отчёта в веб-админке: полный отчёт с адресом ноды и вид пользователя —
// только включённые строки и серверы с этим выходом.
func TestGeoAdminReport(t *testing.T) {
	a, _, _ := geoApp(t)
	ctx := context.Background()
	if _, err := a.AdminWebGeoReport(ctx, geoDE); !errors.Is(err, model.ErrGeoNoReport) {
		t.Fatalf("до проверки: %v", err)
	}
	a.geoOnce(ctx)
	a.botCfg.GeoCheck.Exits = map[string]string{geoRU: geoDE}
	r, err := a.AdminWebGeoReport(ctx, geoDE)
	if err != nil || !strings.Contains(string(r.Detail), "198.51.100.34") || r.CheckedAt == "" {
		t.Fatalf("отчёт: %v %.100s", err, r.Detail)
	}
	if want := []string{"🇩🇪 Германия", "🇷🇺 → 🇩🇪 Мост <1>", "🇷🇺 → 🇳🇱 Мост"}; !slices.Equal(r.Hosts, want) {
		t.Fatalf("серверы: %v", r.Hosts)
	}
	if len(r.User) != 4 || strings.Contains(strings.Join(r.User[1].Lines, "\n"), "OpenAI API") || !slices.Contains(r.User[1].Lines, "🚫 Claude — недоступно") {
		t.Fatalf("вид пользователя: %+v", r.User)
	}
	if r, err := a.AdminWebGeoReport(ctx, geoRU); err != nil || len(r.Hosts) != 0 {
		t.Fatalf("мост: %v %v", r.Hosts, err)
	}
}

// Нода хоста неизвестна: чужой отчёт не показывается, а админ видит, какой хост
// пропущен. DNS снимает вопрос.
func TestGeoUnknownHostNode(t *testing.T) {
	a, fm, p := geoApp(t)
	ctx := context.Background()
	p.mu.Lock()
	p.deAddr = "germany.example.com"
	p.mu.Unlock()
	ips := map[string][]string{}
	a.geo.lookup = func(_ context.Context, host string) ([]string, error) {
		if ip := ips[host]; ip != nil {
			return ip, nil
		}
		return nil, errors.New("no such host")
	}
	p.setUser(geoActive, "sq-de")
	a.geoOnce(ctx)
	if servers, _, _ := a.geoUserServers(ctx, geoUser); len(servers) != 0 {
		t.Fatalf("показан отчёт наугад: %v", geoServerNames(servers))
	}
	if got := a.AdminWebGeoCheck(ctx).Unlinked; !slices.Equal(got, []string{"🇩🇪 Германия"}) {
		t.Fatalf("пропущенные хосты: %v", got)
	}
	a.handleCallback(ctx, cb(100, "gadm:nodes:0"))
	if !strings.Contains(fm.last(), "Не показываются: 🇩🇪 Германия.") {
		t.Fatalf("экран нод: %s", fm.last())
	}
	ips["germany.example.com"], ips["de.example.com"], ips["nl.example.com"] = []string{"198.51.100.1"}, []string{"198.51.100.1"}, []string{"198.51.100.2"}
	a.geoOnce(ctx)
	want := map[string][]string{geoDE: {"🇩🇪 Германия"}}
	check := func(step string) {
		t.Helper()
		if servers, _, _ := a.geoUserServers(ctx, geoUser); !maps.EqualFunc(geoServerNames(servers), want, slices.Equal[[]string]) {
			t.Fatalf("%s: %v", step, geoServerNames(servers))
		}
	}
	check("DNS ответил")
	clear(ips)
	a.geoOnce(ctx)
	check("DNS моргнул")
}

// Выходную ноду удалили в панели: остальные настройки сохраняются, выход
// выключенного инбаунда не теряется, причина сбоя панели видна.
func TestGeoSettingsSurvivePanelChanges(t *testing.T) {
	a, fm, _ := geoApp(t)
	ctx := context.Background()
	exits := map[string]string{geoRU: "deleted-node", geoRU + "/ib-off": geoDE}
	a.botCfg.GeoCheck.Exits = maps.Clone(exits)
	g := a.geoCfg()
	g.Days = 3
	if err := a.AdminWebSetGeoCheck(ctx, g); err != nil || a.geoCfg().Days != 3 || !maps.Equal(a.geoCfg().Exits, exits) {
		t.Fatalf("период: %v %+v", err, a.geoCfg())
	}
	a.handleCallback(ctx, cb(100, "gadm:n:"+geoRU))
	a.handleCallback(ctx, cb(100, "gadm:ib:ib-ru-nl"))
	a.handleCallback(ctx, cb(100, "gadm:set:"+geoNL))
	if a.geoCfg().Exits[geoRU+"/ib-ru-nl"] != geoNL {
		t.Fatalf("выход из бота не сохранился: %v", a.geoCfg().Exits)
	}

	// Другая панель: прежние ноды не показываются, причина сбоя названа.
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Forbidden"}`))
	}))
	t.Cleanup(down.Close)
	a.panel = remnawave.New(model.PanelConfig{Mode: model.ModeRemote, BaseURL: down.URL, APIToken: "t"})
	a.geoCheckNow()
	a.geoOnce(ctx)
	if d := a.AdminWebGeoCheck(ctx); len(d.Nodes) != 0 || !strings.Contains(d.NodesError, "HTTP 403") {
		t.Fatalf("после смены панели: %d нод, %q", len(d.Nodes), d.NodesError)
	}
	a.handleCallback(ctx, cb(100, "menu:geo"))
	if !strings.Contains(fm.last(), "HTTP 403") {
		t.Fatalf("в боте нет причины: %s", fm.last())
	}
}

// Кнопка и экран есть только при действующей подписке и включённом разделе.
func TestGeoUserScreen(t *testing.T) {
	a, fm, p := geoApp(t)
	ctx := context.Background()
	const list = "geo:list"

	a.showMySubs(ctx, geoUser)
	if hasCallback(fm, list) {
		t.Fatal("кнопка есть до первой проверки")
	}
	a.geoOnce(ctx)
	a.showMySubs(ctx, geoUser)
	if !hasCallback(fm, list) {
		t.Fatal("кнопки нет при действующей подписке")
	}
	if !a.MiniSubscription(ctx, geoUser).Geo {
		t.Fatal("мини-апп не знает о разделе")
	}

	a.handleCallback(ctx, cb(geoUser, list))
	if !hasCallback(fm, "geo:s:spotify") || !hasCallback(fm, "geo:m:servers") {
		t.Fatalf("список сервисов: %v", kbLabels(fm.lastKB))
	}
	a.handleCallback(ctx, cb(geoUser, "geo:m:servers"))
	if !hasCallback(fm, "geo:v:"+geoDE) || !hasCallback(fm, "geo:v:"+geoRU) || !hasCallback(fm, "menu:mysubs") {
		t.Fatalf("список серверов: %v", kbLabels(fm.lastKB))
	}
	a.handleCallback(ctx, cb(geoUser, "geo:v:"+geoRU))
	text := fm.last()
	for _, want := range []string{"Мост &lt;1&gt;", "🇳🇱 <b>Нидерланды</b> — совпало в 88% проверок", "🚫 Claude — недоступно", "✅ Gemini 🇳🇱",
		"⚠️ YouTube Premium — работает с ограничениями", "🇩🇪 <b>Германия</b>: ChatGPT", "✅ Поиск Google без капчи"} {
		if !strings.Contains(text, want) {
			t.Errorf("нет %q в:\n%s", want, text)
		}
	}
	// Выключенные блоки и строки, адреса ноды.
	for _, no := range []string{"OpenAI API", "JetBrains", "maxmind", "Риск", "198.51.100", "ru.example.com"} {
		if strings.Contains(text, no) {
			t.Errorf("лишнее %q в:\n%s", no, text)
		}
	}

	dto := a.MiniGeo(ctx, geoUser)
	if len(dto.Servers) != 3 || len(dto.Servers[0].Blocks) != 4 || dto.Error != "" {
		t.Fatalf("мини-апп: %+v", dto)
	}

	// Чужая или скрытая нода по прямому нажатию не открывается.
	p.setUser(geoActive, "sq-de")
	a.handleCallback(ctx, cb(geoUser, "geo:v:"+geoNL))
	if text := fm.last(); !strings.Contains(text, "Германия") || strings.Contains(text, "Нидерланды</b>\n🕒") {
		t.Fatalf("чужой сервер: %s", text)
	}

	for name, state := range map[string]string{
		"истекла":   `"status":"EXPIRED","expireAt":"2024-01-01T00:00:00.000Z"`,
		"исчерпана": `"status":"LIMITED","expireAt":"2030-01-01T00:00:00.000Z"`,
		"отключена": `"status":"DISABLED","expireAt":"2030-01-01T00:00:00.000Z"`,
	} {
		p.setUser(state, "sq-all")
		a.showMySubs(ctx, geoUser)
		if hasCallback(fm, list) || a.MiniSubscription(ctx, geoUser).Geo || len(a.MiniGeo(ctx, geoUser).Servers) != 0 {
			t.Errorf("подписка %s, а раздел доступен", name)
		}
	}
	p.setUser(geoActive, "sq-all")
	a.botCfg.GeoCheck.Enabled = false
	a.showMySubs(ctx, geoUser)
	if hasCallback(fm, list) || len(a.MiniGeo(ctx, geoUser).Servers) != 0 {
		t.Fatal("выключенный раздел доступен")
	}
}

func TestGeoAdminScreens(t *testing.T) {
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
	tap("menu:iface")
	if !hasCallback(fm, "menu:geo") {
		t.Fatal("нет входа в раздел")
	}
	tap("menu:geo")
	if text := fm.last(); !strings.Contains(text, "Проверено нод: 3 из 3") || !strings.Contains(text, "раз в 7 дн.") {
		t.Fatalf("главный экран: %s", text)
	}
	tap("gadm:toggle")
	if a.geoCfg().Enabled {
		t.Fatal("раздел не выключился")
	}
	tap("gadm:b:path")
	if !a.geoCfg().BlockOn(model.GeoBlockPath) || !hasCallback(fm, "gadm:i:path:google") {
		t.Fatalf("блок «Задержка»: %v", kbLabels(fm.lastKB))
	}
	tap("gadm:i:path:google")
	if a.geoCfg().ItemOn(model.GeoBlockPath, "google") {
		t.Fatal("строка не скрылась")
	}
	tap("gadm:i:path:google")
	if !a.geoCfg().ItemOn(model.GeoBlockPath, "google") {
		t.Fatal("строка не вернулась")
	}

	tap("gadm:days")
	a.handleMessage(ctx, msgText(100, "0"))
	if a.geoCfg().Days != 7 {
		t.Fatal("принят период 0")
	}
	a.handleMessage(ctx, msgText(100, "3"))
	if a.geoCfg().Days != 3 {
		t.Fatalf("период: %d", a.geoCfg().Days)
	}

	tap("gadm:n:" + geoRU)
	tap("gadm:x:0")
	tap("gadm:set:" + geoDE)
	tap("gadm:ib:ib-ru-nl")
	tap("gadm:set:" + geoNL)
	if got := a.geoCfg().Exits; !maps.Equal(got, map[string]string{geoRU: geoDE, geoRU + "/ib-ru-nl": geoNL}) {
		t.Fatalf("выходы: %v", got)
	}
	tap("gadm:ib:ib-ru-nl")
	tap("gadm:set:")
	tap("gadm:x:0")
	tap("gadm:set:self")
	if got := a.geoCfg().Exits; len(got) != 0 {
		t.Fatalf("выходы не сброшены: %v", got)
	}
	// Не админу раздел закрыт.
	a.handleCallback(ctx, cb(geoUser, "gadm:toggle"))
	if a.geoCfg().Enabled {
		t.Fatal("раздел переключил не админ")
	}
}
