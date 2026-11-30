package web

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testSub = "https://sub.example.com/abc"

func TestOpenLinkSealRoundTrip(t *testing.T) {
	key := openLinkKey(fakeBotToken)
	now := time.Unix(1_800_000_000, 0)
	link := "appone://add/" + testSub
	tok, err := sealOpenLink(key, link, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(tok, "sub.example.com") || strings.Contains(tok, "appone") {
		t.Fatalf("ссылка видна в токене: %s", tok)
	}
	got, err := openOpenLink(key, tok, now)
	if err != nil || got != link {
		t.Fatalf("расшифровка: %q, %v", got, err)
	}
	if _, err := openOpenLink(key, tok, now.Add(2*time.Hour)); err == nil {
		t.Fatal("просроченный токен принят")
	}
	if _, err := openOpenLink(openLinkKey("999:OTHER"), tok, now); err == nil {
		t.Fatal("токен другого бота принят")
	}
	raw := []byte(tok)
	raw[len(raw)/2] ^= 1
	if _, err := openOpenLink(key, string(raw), now); err == nil {
		t.Fatal("испорченный токен принят")
	}
	for _, bad := range []string{"", "!!!", "AAAA"} {
		if _, err := openOpenLink(key, bad, now); err == nil {
			t.Fatalf("мусорный токен %q принят", bad)
		}
	}
}

// Переходник не открывает то, что открывается и без него, и исполняемые схемы.
func TestOpenLinkRefusesForeignSchemes(t *testing.T) {
	key := openLinkKey(fakeBotToken)
	now := time.Unix(1_800_000_000, 0)
	for _, link := range []string{
		"https://example.com/x", "HTTP://example.com", "javascript:alert(1)", " javascript:alert(1)",
		"data:text/html,x", "vbscript:x", "file:///etc/passwd", "noscheme", ":x", "1abc://x",
	} {
		if needsOpenRelay(link) {
			t.Errorf("needsOpenRelay(%q) = true", link)
		}
		tok, err := sealOpenLink(key, link, now.Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := openOpenLink(key, tok, now); err == nil {
			t.Errorf("переходник открыл %q", link)
		}
	}
	for _, link := range []string{"appone://add/x", "app-two+x.y://import?url=x", "market://details?id=x", "tg://resolve?domain=x"} {
		if !needsOpenRelay(link) {
			t.Errorf("needsOpenRelay(%q) = false", link)
		}
	}
	if needsOpenRelay("appone://" + strings.Repeat("a", openLinkMax)) {
		t.Error("слишком длинная ссылка пошла через переходник")
	}
}

func connectFixture() MiniConnectDTO {
	app := MiniConnectAppDTO{
		Name:     "AppOne",
		Deeplink: "appone://add/" + testSub,
		Installs: []MiniConnectButtonDTO{
			{Text: "Store", URL: "https://store.example.com/appone"},
			{Text: "Market", URL: "market://details?id=x"},
		},
		Copies: []MiniConnectButtonDTO{{Text: "Copy", URL: testSub, Copy: true}},
		More: []MiniConnectBlockDTO{{Title: "Ещё", Buttons: []MiniConnectButtonDTO{
			{Text: "Open", URL: "appone://open"},
			{Text: "Copy", URL: "appone://copy", Copy: true},
		}}},
	}
	apps := []MiniConnectAppDTO{app}
	return MiniConnectDTO{
		SubURL:    testSub,
		Platforms: []MiniConnectPlatformDTO{{Key: "android", Label: "Android", Apps: apps}},
		Android:   apps,
	}
}

func TestWithOpenLinks(t *testing.T) {
	key := openLinkKey(fakeBotToken)
	now := time.Unix(1_800_000_000, 0)
	in := connectFixture()
	out := withOpenLinks(in, key, now)

	if in.Platforms[0].Apps[0].OpenURL != "" || in.Android[0].Installs[1].OpenURL != "" || in.Android[0].More[0].Buttons[0].OpenURL != "" {
		t.Fatal("исходный ответ изменён — он может быть общим с кэшем")
	}
	for _, apps := range [][]MiniConnectAppDTO{out.Platforms[0].Apps, out.Android} {
		a := apps[0]
		check := func(what, via, want string) {
			t.Helper()
			if !strings.HasPrefix(via, openLinkPath) {
				t.Fatalf("%s: нет переходника: %q", what, via)
			}
			got, err := openOpenLink(key, strings.TrimPrefix(via, openLinkPath), now.Add(openLinkTTL-time.Minute))
			if err != nil || got != want {
				t.Fatalf("%s: %q, %v", what, got, err)
			}
		}
		check("добавить подписку", a.OpenURL, a.Deeplink)
		check("установка не по http", a.Installs[1].OpenURL, "market://details?id=x")
		check("кнопка раздела", a.More[0].Buttons[0].OpenURL, "appone://open")
		if a.Installs[0].OpenURL != "" {
			t.Fatal("http-ссылке дан переходник")
		}
		if a.Copies[0].OpenURL != "" || a.More[0].Buttons[1].OpenURL != "" {
			t.Fatal("кнопке копирования дан переходник")
		}
	}
	if _, err := openOpenLink(key, strings.TrimPrefix(out.Android[0].OpenURL, openLinkPath), now.Add(openLinkTTL+time.Minute)); err == nil {
		t.Fatal("токен живёт дольше срока")
	}
}

type connectMini struct {
	*fakeMini
	miniOff bool
}

func (c *connectMini) MiniEnabled() bool { return !c.miniOff }
func (c *connectMini) MiniConnect(context.Context, int64) MiniConnectDTO {
	return connectFixture()
}

func connectServer(t *testing.T, c *connectMini) http.Handler {
	t.Helper()
	s := newServer(nil, nil)
	s.allowPlainHTTP = true
	s.SetMiniApp(c)
	return s.wrap(s.mux())
}

func getConnect(t *testing.T, h http.Handler, tok string) MiniConnectDTO {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, gateReq(http.MethodGet, "/api/miniapp/connect", "", tok, "203.0.113.10"))
	if w.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", w.Code, w.Body.String())
	}
	var d MiniConnectDTO
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// Переходник — только мини-аппу: в браузере ссылка открывается напрямую.
func TestMiniConnectOpenLinksOnlyInTelegram(t *testing.T) {
	c := &connectMini{fakeMini: &fakeMini{}}
	h := connectServer(t, c)

	mini := getConnect(t, h, issueJWT(1000000001, false, jwtKey(fakeBotToken), time.Hour, 0, 0))
	if !strings.HasPrefix(mini.Platforms[0].Apps[0].OpenURL, openLinkPath) || !strings.HasPrefix(mini.Android[0].OpenURL, openLinkPath) {
		t.Fatalf("мини-апп без переходника: %+v", mini.Platforms[0].Apps[0])
	}
	web := getConnect(t, h, webToken(c.fakeMini, 1000000001, 0))
	if web.Platforms[0].Apps[0].OpenURL != "" {
		t.Fatalf("кабинету дан переходник: %+v", web.Platforms[0].Apps[0])
	}
}

func TestMiniOpenPage(t *testing.T) {
	c := &connectMini{fakeMini: &fakeMini{}}
	h := connectServer(t, c)
	mini := getConnect(t, h, issueJWT(1000000001, false, jwtKey(fakeBotToken), time.Hour, 0, 0))
	path := mini.Platforms[0].Apps[0].OpenURL

	get := func(p string) (*http.Response, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, gateReq(http.MethodGet, p, "", "", "203.0.113.10"))
		resp := w.Result()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}

	resp, body := get(path)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("переходник: %d %s", resp.StatusCode, body)
	}
	if !strings.Contains(body, `href="appone://add/https://sub.example.com/abc"`) || !strings.Contains(body, openRelayJS) {
		t.Fatalf("на странице нет ссылки или скрипта:\n%s", body)
	}
	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "script-src "+openRelayHash) || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP: %q", csp)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("заголовки: %v", resp.Header)
	}

	if resp, body := get(openLinkPath + "AAAA"); resp.StatusCode != http.StatusNotFound || !strings.Contains(body, "Ссылка устарела") {
		t.Fatalf("плохой токен: %d %s", resp.StatusCode, body)
	}
	if resp, _ := get(openLinkPath); resp.StatusCode == http.StatusOK && strings.Contains(resp.Header.Get("Content-Security-Policy"), openRelayHash) {
		t.Fatal("переходник без токена")
	}

	c.miniOff = true
	if resp, _ := get(path); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("мини-апп выключен, а переходник отвечает: %d", resp.StatusCode)
	}
}

// Ссылка, подставленная в разметку, экранируется.
func TestMiniOpenPageEscapes(t *testing.T) {
	s := newServer(nil, nil)
	s.allowPlainHTTP = true
	s.SetMiniApp(&connectMini{fakeMini: &fakeMini{}})
	h := s.wrap(s.mux())
	tok, err := sealOpenLink(openLinkKey(fakeBotToken), `appone://x"><script>alert(1)</script>`, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, gateReq(http.MethodGet, openLinkPath+tok, "", "", "203.0.113.10"))
	body := w.Body.String()
	if w.Code != http.StatusOK || strings.Contains(body, "<script>alert") || !strings.Contains(body, "&#34;&gt;&lt;script&gt;") {
		t.Fatalf("ссылка не экранирована: %d\n%s", w.Code, body)
	}
}
