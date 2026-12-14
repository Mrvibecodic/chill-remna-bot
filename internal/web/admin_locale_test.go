package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"remnabot/internal/model"
)

func TestAdminPageLanguages(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	server := newServer(nil, p)
	for _, tc := range []struct {
		query, language, title, dictionary string
	}{
		{"", "ru", "Административный кабинет", `id="admin-i18n">{}<`},
		{"?lang=en", "en", "Admin panel", `"Войти":"Sign in"`},
		{"?lang=unsupported", "ru", "Административный кабинет", `id="admin-i18n">{}<`},
	} {
		res := httptest.NewRecorder()
		server.handleAdminPage(res, httptest.NewRequest(http.MethodGet, "https://example.test/admin/"+tc.query, nil))
		if res.Code != http.StatusOK || res.Header().Get("Content-Language") != tc.language || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: status %d, headers %v", tc.query, res.Code, res.Header())
		}
		if csp := res.Header().Get("Content-Security-Policy"); strings.Contains(csp, "unsafe-inline") || !strings.Contains(csp, "script-src 'self'") {
			t.Fatalf("%s: CSP %q", tc.query, csp)
		}
		body := res.Body.String()
		for _, element := range []string{
			`<html lang="` + tc.language + `"`, `<title data-i18n="Административный кабинет">` + tc.title + `</title>`,
			`<button id="signin"`, `href="?lang=en"`, `href="?lang=ru"`, tc.dictionary,
			`<script src="static/core.js?v=` + adminAssetVersion + `"></script>`,
			`<script src="static/app.js?v=`,
		} {
			if !strings.Contains(body, element) {
				t.Errorf("%s: page is missing %q", tc.query, element)
			}
		}
		if strings.Contains(body, "{{") {
			t.Errorf("%s: unreplaced placeholder in page", tc.query)
		}
		// Встроенных скриптов нет: CSP их запрещает.
		if regexp.MustCompile(`<script>|<script\s+(?:[^s>]|s[^r])[^>]*>[^<]`).MatchString(strings.ReplaceAll(body, `<script type="application/json" id="admin-i18n">`, "")) {
			t.Errorf("%s: page contains an inline script", tc.query)
		}
	}
}

func TestAdminStaticAssets(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	server := newServer(nil, p)
	get := func(path, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "https://example.test"+path, nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		server.mux().ServeHTTP(w, r)
		return w
	}
	for _, name := range append([]string{"admin.css"}, adminScripts...) {
		w := get("/admin/static/"+name+"?v="+adminAssetVersion, "")
		if w.Code != http.StatusOK || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Body.Len() == 0 {
			t.Fatalf("%s: status %d", name, w.Code)
		}
		if strings.HasSuffix(name, ".js") != strings.HasPrefix(w.Header().Get("Content-Type"), "text/javascript") {
			t.Fatalf("%s: content type %q", name, w.Header().Get("Content-Type"))
		}
		if again := get("/admin/static/"+name, w.Header().Get("ETag")); again.Code != http.StatusNotModified {
			t.Fatalf("%s: conditional request status %d", name, again.Code)
		}
	}
	for _, path := range []string{"/admin/static/en.json", "/admin/static/missing.js", "/admin/static/..%2fadmin.html"} {
		if w := get(path, ""); w.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d", path, w.Code)
		}
	}
	off := newServer(nil, &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: false}, id: 42})
	w := httptest.NewRecorder()
	off.mux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://example.test/admin/static/core.js", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("disabled cabinet serves assets: %d", w.Code)
	}
}

func TestAdminPathRedirect(t *testing.T) {
	server := newServer(nil, &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42})
	w := httptest.NewRecorder()
	server.mux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://example.test/admin?lang=en", nil))
	if w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/admin/?lang=en" {
		t.Fatalf("status %d, location %q", w.Code, w.Header().Get("Location"))
	}
	off := newServer(nil, &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: false}, id: 42})
	w = httptest.NewRecorder()
	off.mux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://example.test/admin", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("disabled cabinet redirects: %d", w.Code)
	}
}

func TestAdminCustomPath(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true, Path: "/panel-7f3k/"}, id: 42}
	server := newServer(nil, p)
	get := func(path string) int {
		w := httptest.NewRecorder()
		server.mux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://example.test"+path, nil))
		return w.Code
	}
	for path, want := range map[string]int{
		"/panel-7f3k/":                 http.StatusOK,
		"/panel-7f3k/?lang=en":         http.StatusOK,
		"/panel-7f3k/static/core.js":   http.StatusOK,
		"/panel-7f3k/static/admin.css": http.StatusOK,
		"/panel-7f3k/other":            http.StatusNotFound,
		"/admin/":                      http.StatusNotFound,
		"/admin/static/core.js":        http.StatusNotFound,
		"/admin":                       http.StatusNotFound,
		"/panel-7f3k":                  http.StatusMovedPermanently,
	} {
		if got := get(path); got != want {
			t.Errorf("%s: status %d, want %d", path, got, want)
		}
	}
}

// adminLiterals возвращает русские строки кабинета: строковые литералы
// скриптов и подписи data-i18n разметки.
func adminLiterals(t *testing.T) map[string]bool {
	t.Helper()
	cyrillic := regexp.MustCompile(`[А-Яа-яЁё]`)
	literal := regexp.MustCompile(`'((?:[^'\\\n]|\\.)*)'`)
	comment := regexp.MustCompile(`(?m)^\s*//.*$`)
	found := map[string]bool{}
	for _, name := range adminScripts {
		src := comment.ReplaceAllString(string(adminAssets[name].body), "")
		for _, m := range literal.FindAllStringSubmatch(src, -1) {
			if !cyrillic.MatchString(m[1]) {
				continue
			}
			value, err := strconv.Unquote(`"` + strings.ReplaceAll(strings.ReplaceAll(m[1], `"`, `\"`), `\'`, `'`) + `"`)
			if err != nil {
				t.Fatalf("%s: literal %q: %v", name, m[1], err)
			}
			found[value] = true
		}
		// Русский текст в шаблонных строках и двойных кавычках не попал бы в словарь.
		for _, m := range regexp.MustCompile("`[^`]*`|\"[^\"\\n]*\"").FindAllString(src, -1) {
			if cyrillic.MatchString(m) {
				t.Errorf("%s: Russian text outside single-quoted literal: %s", name, m)
			}
		}
	}
	for _, m := range regexp.MustCompile(`data-i18n="([^"]+)"`).FindAllStringSubmatch(adminPageTemplate, -1) {
		found[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`data-i18n-attr="([^"]+)"`).FindAllStringSubmatch(adminPageTemplate, -1) {
		for _, pair := range strings.Split(m[1], ";") {
			if _, phrase, ok := strings.Cut(pair, "="); ok {
				found[phrase] = true
			}
		}
	}
	return found
}

// Каждая русская строка кабинета переведена, и в словаре нет фраз, которых
// в кабинете уже нет.
func TestAdminEnglishDictionaryComplete(t *testing.T) {
	dict := adminDictionary()
	used := adminLiterals(t)
	for phrase := range used {
		if strings.TrimSpace(dict[phrase]) == "" {
			t.Errorf("no English translation for %q", phrase)
		}
	}
	for phrase := range dict {
		if !used[phrase] {
			t.Errorf("unused translation %q", phrase)
		}
	}
	cyrillic := regexp.MustCompile(`[А-Яа-яЁё]`)
	for phrase, english := range dict {
		if cyrillic.MatchString(english) {
			t.Errorf("translation of %q contains Russian text: %q", phrase, english)
		}
	}
	// Вне литералов русского текста быть не должно: разметка переводится по data-i18n.
	visible := regexp.MustCompile(`>([^<>{}]*[А-Яа-яЁё][^<>{}]*)<`)
	for _, m := range visible.FindAllStringSubmatch(adminPageTemplate, -1) {
		if !used[strings.TrimSpace(m[1])] {
			t.Errorf("page text %q is not translatable", m[1])
		}
	}
	raw, _ := json.Marshal(dict)
	if len(raw) == 0 {
		t.Fatal("empty dictionary")
	}
}

// Страница не пользуется встроенными диалогами браузера и обработчиками в разметке.
func TestAdminScriptsAvoidNativeDialogs(t *testing.T) {
	native := regexp.MustCompile(`(^|[^\w.])(alert|confirm|prompt)\(`)
	inline := regexp.MustCompile(`\son[a-z]+="`)
	for _, name := range adminScripts {
		src := string(adminAssets[name].body)
		if loc := native.FindStringIndex(src); loc != nil {
			t.Errorf("%s: native dialog near %q", name, src[loc[0]:min(len(src), loc[1]+40)])
		}
		if strings.Contains(src, "innerHTML =") && name != "core.js" {
			t.Errorf("%s: innerHTML assignment", name)
		}
	}
	if inline.MatchString(adminPageTemplate) {
		t.Error("page contains inline event handlers")
	}
}

// Страница входа и шапка подписаны названием сервиса из оформления, а не
// зашитым в страницу именем.
func TestAdminBrandName(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	server := newServer(nil, p)
	server.SetMiniApp(&brandMini{ui: WebUIDTO{Name: "Demo 🇳🇱 VPN"}})
	w := httptest.NewRecorder()
	server.mux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/config", nil))
	var config struct {
		Name string `json:"name"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &config) != nil || config.Name != "Demo 🇳🇱 VPN" {
		t.Fatalf("config: %d %s", w.Code, w.Body.String())
	}
	if page := string(adminPages["ru"]); strings.Contains(page, "Chill Remna") {
		t.Fatal("page still carries a hard-coded brand")
	}
}

// Шрифт флагов отдаётся как font/woff2 и разрешён CSP страницы.
func TestAdminFlagsFont(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	server := newServer(nil, p)
	w := httptest.NewRecorder()
	server.mux().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://example.test/admin/static/"+adminFlagsFont, nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "font/woff2" || !strings.HasPrefix(w.Body.String(), "wOF2") {
		t.Fatalf("font: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	if !strings.Contains(adminPageCSP, "font-src 'self'") || !strings.Contains(string(adminAssets["admin.css"].body), "url('"+adminFlagsFont+"')") {
		t.Fatal("flags font is not wired into the page")
	}
}
