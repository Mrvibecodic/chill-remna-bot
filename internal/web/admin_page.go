package web

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

//go:embed admin.html
var adminPageTemplate string

// Скрипты и стили кабинета. Порядок подключения важен: core.js объявляет
// общие помощники, файлы разделов регистрируют разделы, app.js собирает меню.
//
//go:embed admin_static
var adminStaticFS embed.FS

var adminScripts = []string{
	"core.js",
	"s_users.js", "s_plans.js", "s_payments.js", "s_overview.js", "s_requests.js",
	"s_access.js", "s_p2p.js", "s_analytics.js", "s_trial.js", "s_grace.js", "s_addsub.js", "s_gateways.js",
	"s_marketing.js", "s_interface.js", "s_texts.js", "s_welcome.js", "s_menu.js",
	"s_panel.js", "audit_labels.js", "s_system.js", "s_database.js", "s_usercard.js",
	"app.js",
}

// adminAsset — файл кабинета, который отдаётся по <путь кабинета>static/.
type adminAsset struct {
	body        []byte
	contentType string
	etag        string
}

// adminFlagsFont — флаги стран (Twemoji Country Flags, графика CC-BY 4.0,
// см. admin_static/flags-LICENSE.md). Windows не рисует флаги-эмодзи и
// показывает вместо них буквы кода страны; шрифт подключается только для
// символов флагов, остальной текст идёт системным шрифтом.
const adminFlagsFont = "flags.woff2"

var adminAssets, adminAssetVersion = loadAdminAssets()

var adminPages = map[string][]byte{"ru": buildAdminPage("ru"), "en": buildAdminPage("en")}

func loadAdminAssets() (map[string]adminAsset, string) {
	assets := map[string]adminAsset{}
	all := sha256.New()
	for _, name := range append([]string{"admin.css", adminFlagsFont}, adminScripts...) {
		body, err := adminStaticFS.ReadFile("admin_static/" + name)
		if err != nil {
			panic("missing embedded admin asset " + name)
		}
		sum := sha256.Sum256(body)
		all.Write(sum[:])
		kind := "text/javascript; charset=utf-8"
		switch {
		case strings.HasSuffix(name, ".css"):
			kind = "text/css; charset=utf-8"
		case strings.HasSuffix(name, ".woff2"):
			kind = "font/woff2"
		}
		assets[name] = adminAsset{body: body, contentType: kind, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
	}
	return assets, hex.EncodeToString(all.Sum(nil)[:8])
}

// adminDictionary — английские фразы кабинета по русскому ключу.
func adminDictionary() map[string]string {
	raw, err := adminStaticFS.ReadFile("admin_static/en.json")
	if err != nil {
		panic("missing embedded admin translations")
	}
	var dict map[string]string
	if err := json.Unmarshal(raw, &dict); err != nil {
		panic("invalid embedded admin translations: " + err.Error())
	}
	return dict
}

func buildAdminPage(lang string) []byte {
	dict := map[string]string{}
	if lang == "en" {
		dict = adminDictionary()
	}
	// json.Marshal экранирует <, > и &, поэтому словарь безопасен внутри <script>.
	encoded, err := json.Marshal(dict)
	if err != nil {
		panic(err)
	}
	var scripts strings.Builder
	for _, name := range adminScripts {
		scripts.WriteString(`<script src="static/` + name + `?v=` + adminAssetVersion + `"></script>` + "\n")
	}
	current := map[bool]string{true: ` aria-current="page"`, false: ""}
	page := strings.NewReplacer(
		`<html lang="ru"`, `<html lang="`+lang+`"`,
		"{{I18N}}", string(encoded),
		"{{VERSION}}", adminAssetVersion,
		"{{SCRIPTS}}", scripts.String(),
		"{{RU_CURRENT}}", current[lang == "ru"],
		"{{EN_CURRENT}}", current[lang == "en"],
	).Replace(adminPageTemplate)
	if lang == "en" {
		// Заголовок до запуска скриптов: остальное переводит core.js по data-i18n.
		page = strings.Replace(page, ">Административный кабинет</title>", ">"+dict["Административный кабинет"]+"</title>", 1)
	}
	return []byte(page)
}

const adminPageCSP = "default-src 'none'; script-src 'self' https://telegram.org https://oauth.telegram.org; style-src 'self'; font-src 'self'; img-src 'self' blob:; connect-src 'self'; frame-src https://oauth.telegram.org https://telegram.org; base-uri 'none'; frame-ancestors 'none'; form-action 'none'"

func (s *Server) adminPageAvailable(r *http.Request) bool {
	c, id := s.adminConfig()
	return isSecure(r) && c.Enabled && id != 0
}

// handleAdminPath отдаёт страницу и файлы кабинета по пути из настроек.
// Вызывается из общего обработчика, поэтому путь меняется без перезапуска.
// false — запрос не к кабинету.
func (s *Server) handleAdminPath(w http.ResponseWriter, r *http.Request) bool {
	c, _ := s.adminConfig()
	page := c.PagePath()
	// Адрес без косой черты в конце ведёт на страницу, как раньше делал
	// маршрутизатор для /admin.
	if r.URL.Path+"/" == page && s.adminPageAvailable(r) {
		to := page
		if r.URL.RawQuery != "" {
			to += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, to, http.StatusMovedPermanently)
		return true
	}
	rel, ok := strings.CutPrefix(r.URL.Path, page)
	if !ok {
		return false
	}
	if file, ok := strings.CutPrefix(rel, "static/"); ok {
		s.handleAdminStatic(w, r, file)
		return true
	}
	s.handleAdminPage(w, r)
	return true
}

func (s *Server) handleAdminPage(w http.ResponseWriter, r *http.Request) {
	c, _ := s.adminConfig()
	if r.URL.Path != c.PagePath() || !s.adminPageAvailable(r) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", adminPageCSP)
	lang := "ru"
	if r.URL.Query().Get("lang") == "en" {
		lang = "en"
	}
	w.Header().Set("Content-Language", lang)
	_, _ = w.Write(adminPages[lang])
}

// handleAdminStatic отдаёт скрипты и стили кабинета. Файлы не содержат данных,
// но, как и страница, доступны только при включённом кабинете и по HTTPS.
func (s *Server) handleAdminStatic(w http.ResponseWriter, r *http.Request, file string) {
	asset, ok := adminAssets[file]
	if !ok || !s.adminPageAvailable(r) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", asset.contentType)
	w.Header().Set("Content-Security-Policy", adminPageCSP)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("ETag", asset.etag)
	if r.Header.Get("If-None-Match") == asset.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	_, _ = w.Write(asset.body)
}

type adminUsersProvider interface {
	AdminWebUsers(ctx context.Context, query, filter string, page int) ([]model.AdminWebUser, int, error)
}

type adminUserAccessProvider interface {
	AdminWebSetUserAccess(context.Context, int64, string, bool) (model.AdminAccessResult, error)
}

type adminUserDetailProvider interface {
	AdminWebUserDetail(context.Context, int64) (model.AdminWebUserDetail, error)
	AdminWebSetWhitelist(context.Context, int64, bool) error
	AdminWebSetP2PApproval(context.Context, int64, bool) error
	AdminWebSetCabinetApproval(context.Context, int64, bool) error
}

type adminUserDeleteProvider interface {
	AdminWebDeleteUser(context.Context, int64, bool) (model.AdminDeleteUserResult, error)
}

func (s *Server) handleAdminUserDelete(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		DeleteSubscription *bool `json:"delete_subscription"`
		Confirm            bool  `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil || req.DeleteSubscription == nil || !req.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserDeleteProvider](s, w)
	if !ok {
		return
	}
	result, err := p.AdminWebDeleteUser(r.Context(), uid, *req.DeleteSubscription)
	// Удалённая доп-подписка — уже сделанный шаг: о нём ответ сообщает, а не
	// прячет его за общей ошибкой.
	done := result.UserDeleted || result.PaymentsDeleted || result.RequestsDeleted || result.SubscriptionDeleted ||
		(result.SubscriptionRequested && result.AddonDeleted)
	if err != nil && !done {
		http.Error(w, "operation failed; verify user and subscription", http.StatusBadGateway)
		return
	}
	partial := err != nil || !result.PaymentsDeleted || !result.RequestsDeleted || !result.UserDeleted ||
		(result.SubscriptionRequested && (!result.SubscriptionDeleted || !result.AddonDeleted))
	status := http.StatusOK
	if partial {
		status = http.StatusMultiStatus
	}
	writeJSON(w, status, map[string]any{"result": result, "partial": partial})
}

func (s *Server) handleAdminUserDetail(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserDetailProvider](s, w)
	if !ok {
		return
	}
	detail, err := p.AdminWebUserDetail(i18n.WithLanguage(r.Context(), r.Header.Get("X-Admin-Language")), uid)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) adminUserFlag(w http.ResponseWriter, r *http.Request, flag string) {
	if !s.adminWrite(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var extra any
	if err != nil || decoder.Decode(&req) != nil || decoder.Decode(&extra) != io.EOF || req.Enabled == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserDetailProvider](s, w)
	if !ok {
		return
	}
	if flag == "whitelist" {
		err = p.AdminWebSetWhitelist(r.Context(), uid, *req.Enabled)
		if errors.Is(err, model.ErrWhitelistPartial) {
			writeJSON(w, http.StatusMultiStatus, map[string]bool{"partial": true})
			return
		}
		if err != nil {
			http.Error(w, "operation failed", http.StatusConflict)
			return
		}
	} else if flag == "cabinet" {
		err = p.AdminWebSetCabinetApproval(r.Context(), uid, *req.Enabled)
	} else {
		err = p.AdminWebSetP2PApproval(r.Context(), uid, *req.Enabled)
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminUserCabinetApproval(w http.ResponseWriter, r *http.Request) {
	s.adminUserFlag(w, r, "cabinet")
}
func (s *Server) handleAdminUserWhitelist(w http.ResponseWriter, r *http.Request) {
	s.adminUserFlag(w, r, "whitelist")
}
func (s *Server) handleAdminUserP2P(w http.ResponseWriter, r *http.Request) {
	s.adminUserFlag(w, r, "p2p")
}

func (s *Server) handleAdminUserAccess(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		Target  string `json:"target"`
		Blocked *bool  `json:"blocked"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil || req.Blocked == nil || (req.Target != "bot" && req.Target != "sub" && req.Target != "both") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserAccessProvider](s, w)
	if !ok {
		return
	}
	result, err := p.AdminWebSetUserAccess(r.Context(), uid, req.Target, *req.Blocked)
	if err != nil && !result.BotApplied && !result.SubscriptionApplied {
		http.Error(w, "operation failed", http.StatusBadGateway)
		return
	}
	partial := err != nil || ((req.Target == "bot" || req.Target == "both") && !result.BotApplied) || ((req.Target == "sub" || req.Target == "both") && !result.SubscriptionApplied)
	status := http.StatusOK
	if partial {
		status = http.StatusMultiStatus
	}
	writeJSON(w, status, map[string]any{"result": result, "partial": partial})
}

func (s *Server) handleAdminUsers(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminUsersProvider](s, w)
	if !ok {
		return
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 0 || page > 100000 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	users, total, err := p.AdminWebUsers(r.Context(), r.URL.Query().Get("query"), r.URL.Query().Get("filter"), page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": users, "total": total, "page": page})
}

type adminPanelUserSearchProvider interface {
	AdminWebPanelUserSearch(context.Context, string) (model.AdminPanelSearchResult, error)
}

func (s *Server) handleAdminPanelUserSearch(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("query"))
	if query == "" || len(query) > 200 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPanelUserSearchProvider](s, w)
	if !ok {
		return
	}
	result, err := p.AdminWebPanelUserSearch(r.Context(), query)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
