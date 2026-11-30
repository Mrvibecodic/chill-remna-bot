package web

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"html"
	"net/http"
	"strings"
	"time"
)

// Ссылку со своей схемой (appone://…) встроенный браузер Telegram не
// открывает, а tg.openLink принимает только http(s). Поэтому в мини-аппе такие
// ссылки ведут на страницу сервера /miniapp/open/<токен>: Telegram открывает её
// во внешнем браузере, а уже она передаёт ссылку приложению.
//
// Сама ссылка (в ней ссылка подписки) лежит в токене зашифрованной: в адресе,
// логах прокси и истории браузера её нет, а страница открывает только то, что
// выдал сервер.

// openLinkPath — префикс страницы-переходника.
const openLinkPath = "/miniapp/open/"

// openLinkTTL — сколько живёт токен. Считается от загрузки экрана
// «Подключить», а не от нажатия, поэтому с запасом.
const openLinkTTL = 24 * time.Hour

// openLinkMax — потолок длины ссылки; длиннее — без переходника.
const openLinkMax = 2048

const openLinkAAD = "miniapp-open:v1"

var errOpenToken = errors.New("open link: bad token")

func openLinkKey(botToken string) []byte {
	k := sha256.Sum256([]byte("miniapp-open:" + botToken))
	return k[:]
}

func openLinkAEAD(key []byte) (cipher.AEAD, error) {
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

// sealOpenLink шифрует ссылку со сроком годности.
func sealOpenLink(key []byte, link string, exp time.Time) (string, error) {
	g, err := openLinkAEAD(key)
	if err != nil {
		return "", err
	}
	plain := make([]byte, 8, 8+len(link))
	binary.BigEndian.PutUint64(plain, uint64(exp.Unix()))
	plain = append(plain, link...)
	out := make([]byte, g.NonceSize(), g.NonceSize()+len(plain)+g.Overhead())
	if _, err := rand.Read(out); err != nil {
		return "", err
	}
	out = g.Seal(out, out[:g.NonceSize()], plain, []byte(openLinkAAD))
	return base64.RawURLEncoding.EncodeToString(out), nil
}

// openOpenLink расшифровывает токен и проверяет срок.
func openOpenLink(key []byte, token string, now time.Time) (string, error) {
	if token == "" || len(token) > 4*openLinkMax {
		return "", errOpenToken
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		return "", errOpenToken
	}
	g, err := openLinkAEAD(key)
	if err != nil {
		return "", errOpenToken
	}
	if len(raw) < g.NonceSize()+g.Overhead()+8 {
		return "", errOpenToken
	}
	plain, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], []byte(openLinkAAD))
	if err != nil {
		return "", errOpenToken
	}
	if now.Unix() > int64(binary.BigEndian.Uint64(plain[:8])) {
		return "", errOpenToken
	}
	link := string(plain[8:])
	if !needsOpenRelay(link) {
		return "", errOpenToken
	}
	return link, nil
}

// needsOpenRelay — ссылке нужен переходник: схема своя (не http/https) и не
// исполняемая.
func needsOpenRelay(link string) bool {
	if link == "" || len(link) > openLinkMax {
		return false
	}
	i := strings.IndexByte(link, ':')
	if i <= 0 {
		return false
	}
	scheme := strings.ToLower(link[:i])
	for j := 0; j < len(scheme); j++ {
		c := scheme[j]
		if !(c >= 'a' && c <= 'z' || j > 0 && (c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.')) {
			return false
		}
	}
	switch scheme {
	case "http", "https", "javascript", "data", "vbscript", "file", "blob", "about":
		return false
	}
	return true
}

// withOpenLinks проставляет переходник ссылкам со своей схемой. Слайсы
// копируются: ответ может делить память с кэшем.
func withOpenLinks(d MiniConnectDTO, key []byte, now time.Time) MiniConnectDTO {
	exp := now.Add(openLinkTTL)
	via := func(link string) string {
		if !needsOpenRelay(link) {
			return ""
		}
		t, err := sealOpenLink(key, link, exp)
		if err != nil {
			return ""
		}
		return openLinkPath + t
	}
	btns := func(in []MiniConnectButtonDTO) []MiniConnectButtonDTO {
		if in == nil {
			return nil
		}
		out := make([]MiniConnectButtonDTO, len(in))
		for i, b := range in {
			if !b.Copy {
				b.OpenURL = via(b.URL)
			}
			out[i] = b
		}
		return out
	}
	apps := func(in []MiniConnectAppDTO) []MiniConnectAppDTO {
		if in == nil {
			return nil
		}
		out := make([]MiniConnectAppDTO, len(in))
		for i, a := range in {
			a.OpenURL = via(a.Deeplink)
			a.Installs = btns(a.Installs)
			if a.More != nil {
				more := make([]MiniConnectBlockDTO, len(a.More))
				for j, m := range a.More {
					m.Buttons = btns(m.Buttons)
					more[j] = m
				}
				a.More = more
			}
			out[i] = a
		}
		return out
	}
	if d.Platforms != nil {
		ps := make([]MiniConnectPlatformDTO, len(d.Platforms))
		for i, p := range d.Platforms {
			p.Apps = apps(p.Apps)
			ps[i] = p
		}
		d.Platforms = ps
	}
	d.Android = apps(d.Android)
	d.IOS = apps(d.IOS)
	return d
}

// openRelayJS — единственный скрипт страницы-переходника, его хэш зашит в CSP.
const openRelayJS = "location.href=document.getElementById('go').href;"

var openRelayHash = func() string {
	sum := sha256.Sum256([]byte(openRelayJS))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}()

// handleMiniOpen — страница-переходник: сразу пробует открыть приложение и
// показывает кнопку на случай, если браузер требует нажатия.
func (s *Server) handleMiniOpen(w http.ResponseWriter, r *http.Request) {
	if s.mini == nil || !s.mini.MiniEnabled() {
		http.NotFound(w, r)
		return
	}
	link, err := openOpenLink(openLinkKey(s.mini.MiniBotToken()), r.PathValue("token"), time.Now())
	if err != nil {
		writeNoticeTitled(w, http.StatusNotFound, "Ссылка устарела / Link expired",
			"Ссылка устарела. Вернитесь в Telegram и нажмите кнопку ещё раз. / The link has expired — go back to Telegram and tap the button again.")
		return
	}
	var b strings.Builder
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\"><meta name=\"robots\" content=\"noindex\"><title>Открываем приложение… / Opening the app…</title>")
	b.WriteString("<style>body{font-family:system-ui,sans-serif;display:flex;min-height:100vh;margin:0;align-items:center;justify-content:center;background:#f6f7f9;color:#1c1c1e}main{max-width:520px;text-align:center;padding:24px;line-height:1.5}a{display:inline-block;font:inherit;font-weight:600;padding:14px 28px;border-radius:12px;background:#8b3ffd;color:#fff;text-decoration:none}p{color:#6b6b70}@media (prefers-color-scheme:dark){body{background:#111114;color:#f2f2f5}p{color:#a0a0a8}}</style></head><body><main>")
	b.WriteString("<p>Открываем приложение… / Opening the app…</p><a id=\"go\" href=\"")
	b.WriteString(html.EscapeString(link))
	b.WriteString("\">Открыть приложение / Open the app</a>")
	b.WriteString("<p>Если ничего не произошло — установите приложение и нажмите кнопку ещё раз. / If nothing happened, install the app and tap the button again.</p>")
	b.WriteString("<script>")
	b.WriteString(openRelayJS)
	b.WriteString("</script></main></body></html>")

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src "+openRelayHash+"; form-action 'none'; base-uri 'none'; frame-ancestors 'none'")
	_, _ = w.Write([]byte(b.String()))
}
