package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"remnabot/internal/model"
)

type adminAccessProvider interface {
	AdminCabinetAccess() (model.AdminCabinetConfig, int64)
}

type adminSession struct {
	adminID      int64
	version      uint64
	method       string
	expires      time.Time
	restoreEpoch uint64
	csrf         string
}

type adminPreauth struct {
	csrf    string
	expires time.Time
}

const adminPreauthCookie = "__Host-admin_preauth"

func randomAdminToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func (s *Server) handleAdminCSRF(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, id := s.adminConfig()
	if !isSecure(r) || !c.Enabled || id == 0 {
		http.NotFound(w, r)
		return
	}
	cookie, err := randomAdminToken()
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	csrf, err := randomAdminToken()
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	now := time.Now()
	hash := sha256.Sum256([]byte(cookie))
	s.adminMu.Lock()
	if s.adminPreauth == nil {
		s.adminPreauth = make(map[[32]byte]adminPreauth)
	}
	if previous, err := r.Cookie(adminPreauthCookie); err == nil {
		delete(s.adminPreauth, sha256.Sum256([]byte(previous.Value)))
	}
	for key, entry := range s.adminPreauth {
		if !now.Before(entry.expires) {
			delete(s.adminPreauth, key)
		}
	}
	if len(s.adminPreauth) >= 256 {
		var oldest [32]byte
		var first time.Time
		for key, entry := range s.adminPreauth {
			if first.IsZero() || entry.expires.Before(first) {
				oldest, first = key, entry.expires
			}
		}
		delete(s.adminPreauth, oldest)
	}
	s.adminPreauth[hash] = adminPreauth{csrf: csrf, expires: now.Add(5 * time.Minute)}
	s.adminMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: adminPreauthCookie, Value: cookie, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 300})
	writeJSON(w, http.StatusOK, map[string]string{"csrf_token": csrf})
}

func (s *Server) adminRequestSafe(r *http.Request) bool {
	if !adminRequestSafe(r) {
		return false
	}
	token := r.Header.Get("X-Admin-CSRF")
	if len(token) != 43 {
		return false
	}
	if r.URL.Path == "/api/admin/auth/password" || r.URL.Path == "/api/admin/auth/telegram" {
		cookie, err := r.Cookie(adminPreauthCookie)
		if err != nil || len(cookie.Value) != 43 {
			return false
		}
		hash := sha256.Sum256([]byte(cookie.Value))
		s.adminMu.Lock()
		entry, ok := s.adminPreauth[hash]
		s.adminMu.Unlock()
		return ok && time.Now().Before(entry.expires) && subtle.ConstantTimeCompare([]byte(token), []byte(entry.csrf)) == 1
	}
	session, ok := s.adminSessionForRequest(r)
	return ok && subtle.ConstantTimeCompare([]byte(token), []byte(session.csrf)) == 1
}

func (s *Server) consumeAdminPreauth(r *http.Request) bool {
	cookie, err := r.Cookie(adminPreauthCookie)
	if err != nil {
		return false
	}
	hash := sha256.Sum256([]byte(cookie.Value))
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	entry, ok := s.adminPreauth[hash]
	if !ok || !time.Now().Before(entry.expires) || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Admin-CSRF")), []byte(entry.csrf)) != 1 {
		return false
	}
	delete(s.adminPreauth, hash)
	return true
}

type adminSessionEpochProvider interface{ AdminWebSessionEpoch() uint64 }

func (s *Server) adminSessionEpoch() uint64 {
	if p, ok := s.handlers.(adminSessionEpochProvider); ok {
		return p.AdminWebSessionEpoch()
	}
	return 0
}

const adminCookie = "__Host-admin_session"

func (s *Server) adminConfig() (model.AdminCabinetConfig, int64) {
	p, ok := s.handlers.(adminAccessProvider)
	if !ok {
		return model.AdminCabinetConfig{}, 0
	}
	return p.AdminCabinetAccess()
}

func (s *Server) adminSessionConfig(r *http.Request) (model.AdminCabinetConfig, int64) {
	if adminDatabaseStatusRead(r) {
		if p, ok := s.handlers.(adminDatabaseProgressAccessProvider); ok {
			return p.AdminWebDatabaseProgressAccess()
		}
	}
	return s.adminConfig()
}

func adminRequestSafe(r *http.Request) bool {
	if !isSecure(r) || r.Header.Get("X-Admin-Request") != "1" {
		return false
	}
	u, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && u.Scheme == "https" && strings.EqualFold(u.Host, r.Host) && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}

func (s *Server) newAdminSession(w http.ResponseWriter, c model.AdminCabinetConfig, id int64, method string) error {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	csrf, err := randomAdminToken()
	if err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(b[:])
	hash := sha256.Sum256([]byte(token))
	epoch := s.adminSessionEpoch()
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	if s.adminSessions == nil {
		s.adminSessions = make(map[[32]byte]adminSession)
	}
	for k, v := range s.adminSessions {
		if time.Now().After(v.expires) || v.restoreEpoch != epoch {
			delete(s.adminSessions, k)
		}
	}
	if len(s.adminSessions) >= 1024 {
		return errAuth
	}
	s.adminSessions[hash] = adminSession{adminID: id, version: c.SessionVersion, method: method, expires: time.Now().Add(8 * time.Hour), restoreEpoch: epoch, csrf: csrf}
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: token, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 8 * 60 * 60})
	return nil
}

func (s *Server) getAdminSession(r *http.Request) bool {
	_, ok := s.adminSessionForRequest(r)
	return ok
}

func (s *Server) adminSessionForRequest(r *http.Request) (adminSession, bool) {
	if !isSecure(r) {
		return adminSession{}, false
	}
	cookie, err := r.Cookie(adminCookie)
	if err != nil || len(cookie.Value) != 43 {
		return adminSession{}, false
	}
	hash := sha256.Sum256([]byte(cookie.Value))
	s.adminMu.Lock()
	sess, ok := s.adminSessions[hash]
	s.adminMu.Unlock()
	c, id := s.adminSessionConfig(r)
	valid := ok && c.Enabled && id != 0 && sess.adminID == id && sess.version == c.SessionVersion && sess.restoreEpoch == s.adminSessionEpoch() && time.Now().Before(sess.expires) && (sess.method != "telegram" || c.Telegram)
	if !valid {
		return adminSession{}, false
	}
	return sess, true
}

func (s *Server) handleAdminConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	c, id := s.adminConfig()
	if !isSecure(r) || !c.Enabled || id == 0 {
		http.NotFound(w, r)
		return
	}
	username := ""
	if s.mini != nil {
		username = s.mini.CabinetBotUsername()
	}
	var clientID int64
	if s.mini != nil && s.mini.CabinetTGLoginNew() {
		clientID = tgBotID(s.mini.MiniBotToken())
	}
	// Название сервиса из оформления клиентских страниц: им подписан кабинет,
	// в том числе на странице входа. Клиентские страницы показывают его и так.
	name := ""
	if s.mini != nil {
		name = s.mini.WebUI().Name
	}
	writeJSON(w, http.StatusOK, map[string]any{"telegram": c.Telegram, "password": !c.PasswordOff, "bot_username": username, "client_id": clientID, "name": name})
}

var dummyAdminOnce sync.Once
var dummyAdminHash []byte

func (s *Server) handleAdminPassword(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.adminRequestSafe(r) || !s.consumeAdminPreauth(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if s.adminLoginLocked(w) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if decodeAdminJSON(body, &req) != nil || len(req.Password) > 72 || len(req.Login) > 64 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	c, id := s.adminConfig()
	dummyAdminOnce.Do(func() {
		dummyAdminHash, _ = bcrypt.GenerateFromPassword([]byte("unusable random dummy password"), bcrypt.DefaultCost)
	})
	hash := []byte(c.PasswordHash)
	if len(hash) == 0 {
		hash = dummyAdminHash
	}
	passwordOK := bcrypt.CompareHashAndPassword(hash, []byte(req.Password)) == nil
	loginOK := subtle.ConstantTimeCompare([]byte(req.Login), []byte(c.Login)) == 1
	if !c.Enabled || id == 0 || !c.PasswordLogin() || !loginOK || !passwordOK {
		s.adminLoginFailed()
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if err := s.newAdminSession(w, c, id, "password"); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// Учётка администратора одна, поэтому неудачные входы считаются на неё целиком:
// адрес клиента за прокси может прийти из заголовка, которому нельзя верить.
func (s *Server) adminLoginLocked(w http.ResponseWriter) bool {
	if s.adminLoginFails == nil || !s.adminLoginFails.full("admin") {
		return false
	}
	w.Header().Set("Retry-After", "900")
	http.Error(w, "too many attempts", http.StatusTooManyRequests)
	return true
}

func (s *Server) adminLoginFailed() {
	if s.adminLoginFails != nil {
		s.adminLoginFails.add("admin")
	}
}

func (s *Server) handleAdminTelegram(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.adminRequestSafe(r) || !s.consumeAdminPreauth(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	c, id := s.adminConfig()
	if !c.Enabled || !c.Telegram || id == 0 || s.mini == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	body, err := readAllLimited(r, 16*1024)
	var req tgLoginReq
	if err != nil || decodeAdminJSON(body, &req) != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	u, err := s.cabinetTGUser(req)
	if err != nil || u.ID != id {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if req.IDToken != "" {
		parts := strings.Split(req.IDToken, ".")
		if len(parts) != 3 || req.Verifier == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		payload, err := base64.RawURLEncoding.DecodeString(parts[1])
		var claims struct {
			Nonce string `json:"nonce"`
		}
		sum := sha256.Sum256([]byte(req.Verifier))
		want := fmt.Sprintf("%x", sum)
		if err != nil || json.Unmarshal(payload, &claims) != nil || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(want)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	// The legacy widget signature is valid for several minutes; consume it
	// once so a captured login cannot mint additional administrative sessions.
	if req.IDToken == "" {
		key := sha256.Sum256([]byte("admin-widget:" + req.Hash))
		if s.tgUsed == nil || !s.tgUsed.first(key, time.Unix(req.AuthDate, 0).Add(loginTTL), time.Now()) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	if err := s.newAdminSession(w, c, id, "telegram"); err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminSession(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session, ok := s.adminSessionForRequest(r)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "authenticated": true, "expires_at": session.expires.UTC().Format(time.RFC3339), "csrf_token": session.csrf})
}

func (s *Server) handleAdminLogout(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	c, _ := r.Cookie(adminCookie)
	hash := sha256.Sum256([]byte(c.Value))
	s.adminMu.Lock()
	delete(s.adminSessions, hash)
	s.adminMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: "", Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
