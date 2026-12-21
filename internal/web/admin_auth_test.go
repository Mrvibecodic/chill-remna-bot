package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
	"remnabot/internal/model"
)

type torrentPartialProvider struct{ auditTestProvider }

func (*torrentPartialProvider) AdminWebTorrent() model.AdminWebTorrent {
	return model.AdminWebTorrent{}
}
func (*torrentPartialProvider) AdminWebSetTorrent(context.Context, bool, bool, int) error { return nil }
func (*torrentPartialProvider) AdminWebTorrentReports(context.Context, int) ([]model.AdminWebTorrentReport, int, error) {
	return nil, 0, nil
}
func (*torrentPartialProvider) AdminWebTorrentUnblock(context.Context, string) error {
	return model.ErrTorrentUnblockPartial
}
func (*torrentPartialProvider) AdminWebTorrentIgnore(context.Context, int64) (int, bool, error) {
	return 2, false, errors.New("partial")
}
func (*torrentPartialProvider) AdminWebTorrentText(context.Context, string) error { return nil }
func (*torrentPartialProvider) AdminWebTorrentTest(context.Context) error         { return nil }

func TestAdminTorrentTestRequiresSafeRequest(t *testing.T) {
	p := &torrentPartialProvider{auditTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, safe := range []bool{false, true} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/torrent/test", strings.NewReader(`{}`))
		r.AddCookie(cookie)
		if safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if safe && w.Code != http.StatusOK || !safe && w.Code != http.StatusForbidden {
			t.Fatalf("safe=%v status=%d", safe, w.Code)
		}
	}
}

func TestAdminTorrentPartialResult(t *testing.T) {
	p := &torrentPartialProvider{auditTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct{ action, body, expected string }{
		{"ignore", `{"value":"123","confirm":true}`, `"changed":2`},
		{"unblock", `{"value":"203.0.113.7","confirm":true}`, `"ok":true`},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/torrent/actions/"+tc.action, strings.NewReader(tc.body))
		r.AddCookie(cookie)
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		setAdminTestCSRF(s, r)
		w = httptest.NewRecorder()
		s.wrap(s.mux()).ServeHTTP(w, r)
		if w.Code != http.StatusMultiStatus || !strings.Contains(w.Body.String(), `"partial":true`) || !strings.Contains(w.Body.String(), tc.expected) {
			t.Fatalf("%s response: %d %s", tc.action, w.Code, w.Body.String())
		}
		if p.action != "POST /api/admin/torrent/actions/{action}" || p.target != "" || p.status != http.StatusMultiStatus {
			t.Fatalf("%s audit: %q %q %d", tc.action, p.action, p.target, p.status)
		}
	}
}

type adminTestProvider struct {
	Handlers
	cfg model.AdminCabinetConfig
	id  int64
}

type userTorrentTestProvider struct {
	adminTestProvider
	uid  int64
	page int
}

func (p *userTorrentTestProvider) AdminWebUserTorrentReports(_ context.Context, uid int64, page int) ([]model.AdminWebTorrentReport, int, error) {
	p.uid, p.page = uid, page
	return []model.AdminWebTorrentReport{}, 0, nil
}

func TestAdminUserTorrentReportsEndpoint(t *testing.T) {
	p := &userTorrentTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		path   string
		status int
	}{{"/api/admin/users/0/torrent", 400}, {"/api/admin/users/-123/torrent?page=-1", 400}, {"/api/admin/users/-123/torrent?page=2", 200}} {
		r := httptest.NewRequest(http.MethodGet, "https://example.test"+tc.path, nil)
		r.AddCookie(cookie)
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d", tc.path, w.Code)
		}
	}
	if p.uid != -123 || p.page != 2 {
		t.Fatalf("uid=%d page=%d", p.uid, p.page)
	}
}

type analyticsPeriodTestProvider struct {
	adminTestProvider
	from, to string
}

func (p *analyticsPeriodTestProvider) AdminWebAnalyticsPeriod(_ context.Context, from, to string) (model.AdminWebAnalyticsPeriod, error) {
	p.from, p.to = from, to
	return model.AdminWebAnalyticsPeriod{From: from, To: to, AdminAnalyticsTotals: model.AdminAnalyticsTotals{Revenue: 100}}, nil
}

func TestAdminAnalyticsPeriodValidation(t *testing.T) {
	p := &analyticsPeriodTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		query  string
		status int
	}{
		{"from=2026-02-30&to=2026-03-01", 400}, {"from=2026-03-01&to=2026-02-01", 400}, {"from=2026-01-01&to=2026-01-31", 200},
	} {
		r := httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/analytics/period?"+tc.query, nil)
		r.AddCookie(cookie)
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.query, w.Code, w.Body.String())
		}
	}
	if p.from != "2026-01-01" || p.to != "2026-01-31" {
		t.Fatalf("period=%s..%s", p.from, p.to)
	}
}

type botLanguageTestProvider struct {
	adminTestProvider
	language string
}

func (p *botLanguageTestProvider) AdminWebBotLanguage() string { return p.language }
func (p *botLanguageTestProvider) AdminWebSetBotLanguage(_ context.Context, language string) error {
	p.language = language
	return nil
}

func TestAdminBotLanguageProtection(t *testing.T) {
	p := &botLanguageTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}, language: "ru"}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		body   string
		safe   bool
		status int
	}{
		{`{"language":"en"}`, false, 403}, {`{"language":"xx"}`, true, 400}, {`{"language":"en","extra":1}`, true, 400}, {`{"language":"en"}`, true, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/bot-language", strings.NewReader(tc.body))
		r.AddCookie(cookie)
		if tc.safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
	if p.language != "en" {
		t.Fatalf("language=%q", p.language)
	}
}

type resendTestProvider struct {
	adminTestProvider
	calls int
}

func (p *resendTestProvider) AdminWebResendSubscription(_ context.Context, id int64) error {
	if id != 123 {
		return errors.New("wrong id")
	}
	p.calls++
	return nil
}

func (p *resendTestProvider) AdminWebResendReceipt(_ context.Context, id int64) error {
	if id != 123 {
		return errors.New("wrong id")
	}
	p.calls++
	return nil
}

func TestAdminResendSubscriptionProtection(t *testing.T) {
	p := &resendTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		body   string
		safe   bool
		status int
	}{
		{`{"confirm":true}`, false, 403}, {`{"confirm":false}`, true, 400}, {`{"confirm":true,"extra":1}`, true, 400}, {`{"confirm":true}`, true, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/payments/123/resend-subscription", strings.NewReader(tc.body))
		r.AddCookie(cookie)
		if tc.safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
	if p.calls != 1 {
		t.Fatalf("calls=%d", p.calls)
	}
}

func TestAdminResendReceiptProtection(t *testing.T) {
	p := &resendTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		body   string
		safe   bool
		status int
	}{
		{`{"confirm":true}`, false, 403}, {`{"confirm":false}`, true, 400}, {`{"confirm":true,"extra":1}`, true, 400}, {`{"confirm":true}`, true, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/payments/123/resend-receipt", strings.NewReader(tc.body))
		r.AddCookie(cookie)
		if tc.safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
	if p.calls != 1 {
		t.Fatalf("calls=%d", p.calls)
	}
}

func setAdminTestCSRF(s *Server, r *http.Request) {
	if r.URL.Path == "/api/admin/auth/password" || r.URL.Path == "/api/admin/auth/telegram" {
		w := httptest.NewRecorder()
		s.handleAdminCSRF(w, httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/auth/csrf", nil))
		var q struct {
			Token string `json:"csrf_token"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &q)
		for _, cookie := range w.Result().Cookies() {
			r.AddCookie(cookie)
		}
		r.Header.Set("X-Admin-CSRF", q.Token)
		return
	}
	if session, ok := s.adminSessionForRequest(r); ok {
		r.Header.Set("X-Admin-CSRF", session.csrf)
	}
}

type epochTestProvider struct {
	adminTestProvider
	epoch uint64
}

func (p *epochTestProvider) AdminWebSessionEpoch() uint64 { return p.epoch }

func TestAdminSessionRevokedByRestoreEpoch(t *testing.T) {
	p := &epochTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/session", nil)
	r.AddCookie(w.Result().Cookies()[0])
	if !s.getAdminSession(r) {
		t.Fatal("new session invalid")
	}
	p.epoch++
	if s.getAdminSession(r) {
		t.Fatal("old session survived restore")
	}
	p.epoch++
	if s.getAdminSession(r) {
		t.Fatal("old session became valid again")
	}
}

func TestAdminCSRFTokensAreBoundAndExpire(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	s := newServer(nil, p)
	get := func() (*http.Cookie, string) {
		w := httptest.NewRecorder()
		s.handleAdminCSRF(w, httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/auth/csrf", nil))
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("csrf response: %d", w.Code)
		}
		var v struct {
			Token string `json:"csrf_token"`
		}
		if json.Unmarshal(w.Body.Bytes(), &v) != nil || len(w.Result().Cookies()) != 1 {
			t.Fatal("invalid csrf response")
		}
		return w.Result().Cookies()[0], v.Token
	}
	one, token := get()
	_, other := get()
	r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/auth/password", nil)
	r.AddCookie(one)
	r.Header.Set("Origin", "https://example.test")
	r.Header.Set("X-Admin-Request", "1")
	if s.adminRequestSafe(r) {
		t.Fatal("missing token accepted")
	}
	r.Header.Set("X-Admin-CSRF", other)
	if s.adminRequestSafe(r) {
		t.Fatal("other context accepted")
	}
	r.Header.Set("X-Admin-CSRF", token)
	if !s.adminRequestSafe(r) {
		t.Fatal("valid preauth rejected")
	}
	if !s.consumeAdminPreauth(r) || s.consumeAdminPreauth(r) || s.adminRequestSafe(r) {
		t.Fatal("preauth was not single use")
	}
	expiredCookie, expiredToken := get()
	expiredReq := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/auth/password", nil)
	expiredReq.AddCookie(expiredCookie)
	expiredReq.Header.Set("Origin", "https://example.test")
	expiredReq.Header.Set("X-Admin-Request", "1")
	expiredReq.Header.Set("X-Admin-CSRF", expiredToken)
	s.adminMu.Lock()
	for k, v := range s.adminPreauth {
		v.expires = time.Now().Add(-time.Second)
		s.adminPreauth[k] = v
	}
	s.adminMu.Unlock()
	if s.adminRequestSafe(expiredReq) {
		t.Fatal("expired preauth accepted")
	}
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	sessionReq := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/users/42/access", nil)
	sessionReq.AddCookie(w.Result().Cookies()[0])
	sessionReq.Header.Set("Origin", "https://example.test")
	sessionReq.Header.Set("X-Admin-Request", "1")
	sess, ok := s.adminSessionForRequest(sessionReq)
	if !ok {
		t.Fatal("missing session")
	}
	sessionReq.Header.Set("X-Admin-CSRF", token)
	if s.adminRequestSafe(sessionReq) {
		t.Fatal("preauth token accepted for session")
	}
	sessionReq.Header.Set("X-Admin-CSRF", sess.csrf)
	if !s.adminRequestSafe(sessionReq) {
		t.Fatal("session token rejected")
	}
	s.adminMu.Lock()
	for k, v := range s.adminSessions {
		v.expires = time.Now().Add(-time.Second)
		s.adminSessions[k] = v
	}
	s.adminMu.Unlock()
	if s.adminRequestSafe(sessionReq) {
		t.Fatal("expired session accepted")
	}
}

func TestAdminPreauthIsConsumedOnlyOnceConcurrently(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	s := newServer(nil, p)
	r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/auth/password", nil)
	setAdminTestCSRF(s, r)
	var successes atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s.consumeAdminPreauth(r) {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatalf("preauth accepted %d times", successes.Load())
	}
}

func TestAdminCSRFLoginAndMutationFlow(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("correct-horse-battery"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true, Login: "admin", PasswordHash: string(hash)}, id: 42}
	s := newServer(nil, p)
	h := s.wrap(s.mux())
	call := func(method, path, body string, cookie *http.Cookie, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://example.test"+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		if method == http.MethodPost {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			r.Header.Set("X-Admin-CSRF", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := call("GET", "/api/admin/auth/csrf", "", nil, "")
	var challenge struct {
		Token string `json:"csrf_token"`
	}
	if json.Unmarshal(w.Body.Bytes(), &challenge) != nil || len(w.Result().Cookies()) != 1 {
		t.Fatalf("challenge: %d %s", w.Code, w.Body.String())
	}
	preauth := w.Result().Cookies()[0]
	w = call("POST", "/api/admin/auth/password", `{"login":"admin","password":"correct-horse-battery"}`, preauth, challenge.Token)
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 1 {
		t.Fatalf("login: %d %s", w.Code, w.Body.String())
	}
	cookie := w.Result().Cookies()[0]
	w = call("GET", "/api/admin/session", "", cookie, "")
	var session struct {
		Token string `json:"csrf_token"`
	}
	if json.Unmarshal(w.Body.Bytes(), &session) != nil || session.Token == "" || session.Token == challenge.Token {
		t.Fatalf("session: %d %s", w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		token  string
		status int
	}{{"", 403}, {challenge.Token, 403}, {session.Token, 200}} {
		w = call("POST", "/api/admin/users/123/access", `{"target":"bot","blocked":true}`, cookie, tc.token)
		if w.Code != tc.status {
			t.Fatalf("mutation: %d %s", w.Code, w.Body.String())
		}
	}
	w = call("POST", "/api/admin/logout", `{}`, cookie, session.Token)
	if w.Code != http.StatusOK {
		t.Fatalf("logout: %d", w.Code)
	}
	if w = call("GET", "/api/admin/session", "", cookie, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked: %d", w.Code)
	}
}

func TestAdminHTTPSReverseProxy(t *testing.T) {
	const password = "test-admin-password"
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true, Login: "admin", PasswordHash: string(hash)}, id: 42}
	s := newServer(nil, p)
	backend := httptest.NewServer(s.wrap(s.mux()))
	defer backend.Close()
	target, err := url.Parse(backend.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewTLSServer(&httputil.ReverseProxy{Rewrite: func(req *httputil.ProxyRequest) {
		req.SetURL(target)
		req.Out.Host = req.In.Host
		req.SetXForwarded()
	}})
	defer proxy.Close()
	client := proxy.Client()
	client.Jar, err = cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body, token string, status int) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, proxy.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPost {
			req.Header.Set("Origin", proxy.URL)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("X-Admin-Request", "1")
			req.Header.Set("X-Admin-CSRF", token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil || resp.StatusCode != status {
			t.Fatalf("%s %s: got %d, want %d (read error: %v)", method, path, resp.StatusCode, status, err)
		}
		return resp, data
	}
	csrfToken := func(data []byte) string {
		t.Helper()
		var result struct {
			Token string `json:"csrf_token"`
		}
		if err := json.Unmarshal(data, &result); err != nil || result.Token == "" {
			t.Fatalf("missing CSRF token: %v", err)
		}
		return result.Token
	}
	request(http.MethodGet, "/admin/", "", "", http.StatusOK)
	_, challenge := request(http.MethodGet, "/api/admin/auth/csrf", "", "", http.StatusOK)
	login, _ := request(http.MethodPost, "/api/admin/auth/password", `{"login":"admin","password":"`+password+`"}`, csrfToken(challenge), http.StatusOK)
	cookies := login.Cookies()
	if len(cookies) != 1 || cookies[0].Name != adminCookie || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Path != "/" || cookies[0].Domain != "" {
		t.Fatal("login must set a secure host-only session cookie")
	}
	_, session := request(http.MethodGet, "/api/admin/session", "", "", http.StatusOK)
	request(http.MethodPost, "/api/admin/users/123/access", `{"target":"bot","blocked":true}`, "", http.StatusForbidden)
	request(http.MethodPost, "/api/admin/users/123/access", `{"target":"bot","blocked":true}`, csrfToken(session), http.StatusOK)
	request(http.MethodPost, "/api/admin/logout", `{}`, csrfToken(session), http.StatusOK)
	request(http.MethodGet, "/api/admin/session", "", "", http.StatusUnauthorized)
}

type heleketProbeTestProvider struct {
	adminTestProvider
	calls int
}

type restoreAutoPayTestProvider struct {
	adminTestProvider
	calls int
}

func (p *restoreAutoPayTestProvider) AdminWebRestoreAutoPay(_ context.Context, token string) (bool, error) {
	p.calls++
	return token == "restore-1", nil
}

func TestAdminRestoreAutoPayProtection(t *testing.T) {
	p := &restoreAutoPayTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		body   string
		safe   bool
		status int
	}{
		{`{"token":"restore-1","confirm":true}`, false, 403},
		{`{"token":"restore-1","confirm":false}`, true, 400},
		{`{"token":"restore-1","confirm":true,"extra":1}`, true, 400},
		{`{"token":"restore-1","confirm":true}`, true, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/backup/restore/autopay", strings.NewReader(tc.body))
		r.AddCookie(cookie)
		if tc.safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
	if p.calls != 1 {
		t.Fatalf("calls=%d", p.calls)
	}
}

func (p *heleketProbeTestProvider) AdminWebHeleketProbe(context.Context) (int, []string, error) {
	p.calls++
	return 2, []string{"USDT", "BTC"}, nil
}

func TestAdminHeleketProbeProtection(t *testing.T) {
	p := &heleketProbeTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		body   string
		safe   bool
		status int
	}{
		{`{}`, false, 403}, {`{"extra":true}`, true, 400}, {`{}`, true, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/gateways/heleket/probe", strings.NewReader(tc.body))
		r.AddCookie(cookie)
		if tc.safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
	if p.calls != 1 {
		t.Fatalf("calls=%d", p.calls)
	}
}

type externalPaymentTestProvider struct {
	adminTestProvider
	query string
	page  int
}

type unlinkTestProvider struct {
	adminTestProvider
	calls int
	ref   string
}

type linkTestProvider struct {
	adminTestProvider
	calls int
}

func (*linkTestProvider) AdminWebLinkPreview(context.Context, int64, string) (string, string, error) {
	return "ref-5", "ivan", nil
}
func (p *linkTestProvider) AdminWebLink(_ context.Context, _ int64, input, ref string) error {
	if input != "ivan" || ref != "ref-5" {
		return errors.New("wrong target")
	}
	p.calls++
	return nil
}

func TestAdminLinkRequestProtection(t *testing.T) {
	p := &linkTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		body   string
		safe   bool
		status int
	}{
		{`{"input":"ivan"}`, false, 403},
		{`{"input":"ivan"}`, true, 200},
		{`{"input":"ivan","confirm":true}`, true, 400},
		{`{"input":"ivan","ref":"ref-5","confirm":true,"extra":1}`, true, 400},
		{`{"input":"ivan","ref":"ref-5","confirm":true}`, true, 200},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/users/42/link", strings.NewReader(tc.body))
		r.AddCookie(cookie)
		if tc.safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.body, w.Code, w.Body.String())
		}
	}
	if p.calls != 1 {
		t.Fatalf("calls=%d", p.calls)
	}
}

func (*unlinkTestProvider) AdminWebUnlinkPreview(context.Context, int64) (string, string, error) {
	return "ref-5", "ivan", nil
}
func (p *unlinkTestProvider) AdminWebUnlink(_ context.Context, _ int64, ref string) error {
	p.calls++
	p.ref = ref
	return nil
}

func TestAdminUnlinkRequestProtection(t *testing.T) {
	p := &unlinkTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		method, body string
		auth, safe   bool
		status       int
	}{
		{"GET", "", false, false, 401},
		{"GET", "", true, false, 200},
		{"POST", `{"ref":"ref-5","confirm":true}`, true, false, 403},
		{"POST", `{"ref":"ref-5","confirm":false}`, true, true, 400},
		{"POST", `{"ref":"ref-5","confirm":true,"extra":1}`, true, true, 400},
		{"POST", `{"ref":"ref-5","confirm":true}`, true, true, 200},
	} {
		r := httptest.NewRequest(tc.method, "https://example.test/api/admin/users/42/unlink", strings.NewReader(tc.body))
		if tc.auth {
			r.AddCookie(cookie)
		}
		if tc.safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s %s: %d %s", tc.method, tc.body, w.Code, w.Body.String())
		}
	}
	if p.calls != 1 || p.ref != "ref-5" {
		t.Fatalf("calls=%d ref=%q", p.calls, p.ref)
	}
}

func (p *externalPaymentTestProvider) AdminWebPaymentsByExternalID(_ context.Context, page int, query string) ([]model.AdminWebPayment, int, error) {
	p.query, p.page = query, page
	return []model.AdminWebPayment{{ID: "12"}}, 1, nil
}

func TestAdminPaymentExternalSearch(t *testing.T) {
	p := &externalPaymentTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, tc := range []struct {
		path          string
		authenticated bool
		status        int
	}{
		{"/api/admin/payments?external_id=abc&page=2", false, http.StatusUnauthorized},
		{"/api/admin/payments?external_id=abc&user_id=123", true, http.StatusBadRequest},
		{"/api/admin/payments?external_id=abc&page=2", true, http.StatusOK},
	} {
		r := httptest.NewRequest(http.MethodGet, "https://example.test"+tc.path, nil)
		if tc.authenticated {
			r.AddCookie(cookie)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body.String())
		}
	}
	if p.query != "abc" || p.page != 2 {
		t.Fatalf("query=%q page=%d", p.query, p.page)
	}
}

type panelLogTestProvider struct {
	adminTestProvider
	clears int
}

type auditTestProvider struct {
	adminTestProvider
	action, target string
	status         int
}

func (p *auditTestProvider) AdminWebRecordAudit(ctx context.Context, actor int64, action, target string, status int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if actor != 42 {
		return errors.New("wrong actor")
	}
	p.action, p.target, p.status = action, target, status
	return nil
}
func (*auditTestProvider) AdminWebAudit(context.Context, int) ([]model.AdminAuditEntry, int, error) {
	return nil, 0, nil
}

func TestAdminAuditRecordsPatternWithoutRequestBody(t *testing.T) {
	p := &auditTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/users/123/access", strings.NewReader(`{"target":"bot","blocked":true}`))
	r.AddCookie(cookie)
	r.Header.Set("Origin", "https://example.test")
	r.Header.Set("X-Admin-Request", "1")
	setAdminTestCSRF(s, r)
	w = httptest.NewRecorder()
	s.wrap(s.mux()).ServeHTTP(w, r)
	if w.Code != http.StatusOK || p.action != "POST /api/admin/users/{id}/access" || p.target != "123" || p.status != http.StatusOK {
		t.Fatalf("status=%d audit=%q %q %d", w.Code, p.action, p.target, p.status)
	}
}

func TestAdminAuditRecordsCompletedRequestAfterDisconnect(t *testing.T) {
	p := &auditTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	login := httptest.NewRecorder()
	if err := s.newAdminSession(login, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	ctx, disconnect := context.WithCancel(context.Background())
	defer disconnect()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/admin/test/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		disconnect()
	})
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "https://example.test/api/admin/test/123", nil)
	r.AddCookie(login.Result().Cookies()[0])
	w := httptest.NewRecorder()
	s.wrap(mux).ServeHTTP(w, r)
	if ctx.Err() == nil || w.Code != http.StatusAccepted || p.status != http.StatusAccepted ||
		p.action != "POST /api/admin/test/{id}" || p.target != "123" {
		t.Fatalf("after disconnect: HTTP %d, audit %q %q %d", w.Code, p.action, p.target, p.status)
	}
}

type paymentLogCSVTestProvider struct {
	auditTestProvider
	exports int
}

func (p *paymentLogCSVTestProvider) AdminWebPaymentLogCSV(context.Context) ([]byte, int, int64, error) {
	p.exports++
	return []byte("id,detail\n1,paid\n"), 1, 2, nil
}

func TestAdminPaymentLogExportRequiresCSRFAndIsAudited(t *testing.T) {
	p := &paymentLogCSVTestProvider{auditTestProvider: auditTestProvider{
		adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42},
	}}
	s := newServer(nil, p)
	login := httptest.NewRecorder()
	if err := s.newAdminSession(login, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	endpoint := s.wrap(s.mux())
	for _, authorized := range []bool{false, true} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/payment-log/export", nil)
		r.AddCookie(login.Result().Cookies()[0])
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		if authorized {
			setAdminTestCSRF(s, r)
		}
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		if !authorized {
			if w.Code != http.StatusForbidden || p.exports != 0 {
				t.Fatalf("unprotected export: status=%d exports=%d", w.Code, p.exports)
			}
			continue
		}
		if w.Code != http.StatusOK || w.Body.String() != "id,detail\n1,paid\n" ||
			w.Header().Get("X-Log-Rows") != "1" || w.Header().Get("X-Log-Total") != "2" ||
			w.Header().Get("Content-Disposition") != `attachment; filename="payments_log.csv"` ||
			p.exports != 1 || p.action != "POST /api/admin/payment-log/export" || p.status != http.StatusOK {
			t.Fatalf("export: status=%d headers=%v exports=%d audit=%q %d", w.Code, w.Header(), p.exports, p.action, p.status)
		}
	}
}

func (p *panelLogTestProvider) AdminWebAPILog() ([]map[string]any, bool) {
	return []map[string]any{{"method": "GET"}}, true
}
func (p *panelLogTestProvider) AdminWebClearAPILog() bool { p.clears++; return true }

func TestAdminPanelLogClearRequiresSafeRequest(t *testing.T) {
	p := &panelLogTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	for _, safe := range []bool{false, true} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/panel-log/clear", strings.NewReader(`{}`))
		r.AddCookie(cookie)
		if safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if !safe && (w.Code != http.StatusForbidden || p.clears != 0) {
			t.Fatalf("unsafe clear: %d", w.Code)
		}
		if safe && (w.Code != http.StatusOK || p.clears != 1) {
			t.Fatalf("safe clear: %d", w.Code)
		}
	}
}

func (p *adminTestProvider) AdminWebSetUserAccess(_ context.Context, id int64, target string, blocked bool) (model.AdminAccessResult, error) {
	return model.AdminAccessResult{BotApplied: id == 123 && target == "bot" && blocked}, nil
}

func TestAdminTelegramOnlyPermittedIDAndSingleUse(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true, Telegram: true}, id: 42}
	s := newServer(nil, p)
	s.SetMiniApp(&fakeMini{})
	now := time.Now().Unix()
	try := func(id int64, valid bool) int {
		fields := map[string]string{"id": strconv.FormatInt(id, 10), "auth_date": strconv.FormatInt(now, 10)}
		hash := signLogin(fields, fakeBotToken)
		if !valid {
			hash = "bad"
		}
		body, _ := json.Marshal(map[string]any{"id": id, "auth_date": now, "hash": hash})
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/auth/telegram", strings.NewReader(string(body)))
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		setAdminTestCSRF(s, r)
		w := httptest.NewRecorder()
		s.handleAdminTelegram(w, r)
		return w.Code
	}
	if got := try(77, true); got != http.StatusUnauthorized {
		t.Fatalf("other id: %d", got)
	}
	if got := try(42, false); got != http.StatusUnauthorized {
		t.Fatalf("bad signature: %d", got)
	}
	if got := try(42, true); got != http.StatusOK {
		t.Fatalf("valid: %d", got)
	}
	if got := try(42, true); got != http.StatusUnauthorized {
		t.Fatalf("replayed: %d", got)
	}
	p.cfg.Telegram = false
	if got := try(42, true); got != http.StatusUnauthorized {
		t.Fatalf("disabled: %d", got)
	}
}

func (p *adminTestProvider) AdminCabinetAccess() (model.AdminCabinetConfig, int64) {
	return p.cfg, p.id
}

func TestAdminPasswordSessionAndRevocation(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("correct-horse-battery"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true, Login: "admin", PasswordHash: string(hash)}, id: 42}
	s := newServer(nil, p)
	login := func(origin, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/auth/password", strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Admin-Request", "1")
		setAdminTestCSRF(s, r)
		w := httptest.NewRecorder()
		s.handleAdminPassword(w, r)
		return w
	}
	body := `{"login":"admin","password":"correct-horse-battery"}`
	if w := login("https://attacker.test", body); w.Code != http.StatusForbidden {
		t.Fatalf("cross origin: %d", w.Code)
	}
	if w := login("https://example.test", `{"login":"admin","password":"wrong"}`); w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", w.Code)
	}
	for _, invalid := range []string{`{"login":"admin","password":"correct-horse-battery","extra":true}`, body + `{}`} {
		if w := login("https://example.test", invalid); w.Code != http.StatusUnauthorized {
			t.Fatalf("invalid JSON accepted: %d", w.Code)
		}
	}
	w := login("https://example.test", body)
	if w.Code != http.StatusOK {
		t.Fatalf("login: %d", w.Code)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe cookie")
	}
	check := func() int {
		r := httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/session", nil)
		r.AddCookie(cookies[0])
		w := httptest.NewRecorder()
		s.handleAdminSession(w, r)
		if w.Code == http.StatusOK {
			var session struct {
				Authenticated bool   `json:"authenticated"`
				ExpiresAt     string `json:"expires_at"`
			}
			if json.Unmarshal(w.Body.Bytes(), &session) != nil || !session.Authenticated {
				t.Fatalf("session response: %s", w.Body.String())
			}
			if expiry, err := time.Parse(time.RFC3339, session.ExpiresAt); err != nil || !expiry.After(time.Now()) {
				t.Fatalf("invalid expiry: %q", session.ExpiresAt)
			}
		}
		return w.Code
	}
	if got := check(); got != http.StatusOK {
		t.Fatalf("session: %d", got)
	}
	p.cfg.SessionVersion++
	if got := check(); got != http.StatusUnauthorized {
		t.Fatalf("revoked session: %d", got)
	}
	p.cfg.PasswordOff = true
	if w := login("https://example.test", body); w.Code != http.StatusUnauthorized {
		t.Fatalf("password accepted while switched off: %d", w.Code)
	}
	w = httptest.NewRecorder()
	s.handleAdminConfig(w, httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/config", nil))
	if !strings.Contains(w.Body.String(), `"password":false`) {
		t.Fatalf("login page not told that the password is off: %s", w.Body.String())
	}
}

func TestAdminRequestRequiresHTTPSAndOrigin(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "http://example.test/api/admin/auth/password", nil)
	r.Header.Set("Origin", "https://example.test")
	r.Header.Set("X-Admin-Request", "1")
	if adminRequestSafe(r) {
		t.Fatal("plain HTTP accepted")
	}
	r = httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/auth/password", nil)
	r.Header.Set("X-Admin-Request", "1")
	if adminRequestSafe(r) {
		t.Fatal("missing origin accepted")
	}
}

func TestAdminAccessEndpointRequiresSessionAndCSRF(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	call := func(cookieOn, originOn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/users/123/access", strings.NewReader(`{"target":"bot","blocked":true}`))
		if cookieOn {
			r.AddCookie(cookie)
		}
		if originOn {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		return w
	}
	if got := call(false, true).Code; got != http.StatusForbidden {
		t.Fatalf("no session: %d", got)
	}
	if got := call(true, false).Code; got != http.StatusForbidden {
		t.Fatalf("no origin: %d", got)
	}
	resp := call(true, true)
	if resp.Code != http.StatusOK || !strings.Contains(resp.Body.String(), `"bot_applied":true`) {
		t.Fatalf("valid: %d %s", resp.Code, resp.Body.String())
	}
}

func TestAdminRoutesRejectUnauthenticated(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	s := newServer(nil, p)
	routes := []struct{ method, path string }{
		{"GET", "/api/admin/session"}, {"POST", "/api/admin/logout"}, {"GET", "/api/admin/bot-language"}, {"POST", "/api/admin/bot-language"}, {"GET", "/api/admin/users"}, {"GET", "/api/admin/users/123"},
		{"GET", "/api/admin/users/123/unlink"}, {"GET", "/api/admin/users/123/torrent"}, {"POST", "/api/admin/users/123/unlink"}, {"POST", "/api/admin/users/123/link"}, {"POST", "/api/admin/payments/123/resend-subscription"}, {"POST", "/api/admin/payments/123/resend-receipt"},
		{"GET", "/api/admin/access-requests?kind=cabinet"}, {"GET", "/api/admin/users/123/expiry"}, {"POST", "/api/admin/users/123/expiry"},
		{"GET", "/api/admin/users/123/plan-access"}, {"POST", "/api/admin/users/123/plan-access"}, {"GET", "/api/admin/users/123/traffic-limit"}, {"POST", "/api/admin/users/123/traffic-limit"},
		{"GET", "/api/admin/users/123/device-limit"}, {"POST", "/api/admin/users/123/device-limit"}, {"GET", "/api/admin/users/123/squads"}, {"POST", "/api/admin/users/123/squads"}, {"POST", "/api/admin/users/123/external-squad"},
		{"POST", "/api/admin/users/123/access"}, {"POST", "/api/admin/users/123/whitelist"}, {"POST", "/api/admin/users/123/p2p"}, {"POST", "/api/admin/users/123/delete"},
		{"GET", "/api/admin/users/123/grant-options"}, {"POST", "/api/admin/users/123/grant/preview"}, {"POST", "/api/admin/users/123/grant/commit"}, {"GET", "/api/admin/promos"}, {"POST", "/api/admin/promos"},
		{"POST", "/api/admin/promos/delete"}, {"GET", "/api/admin/plans"}, {"POST", "/api/admin/plans"}, {"POST", "/api/admin/plans/vip/delete"},
		{"GET", "/api/admin/plans/vip/delete-preview"}, {"POST", "/api/admin/plans/vip/enabled"}, {"POST", "/api/admin/plans/vip/text"}, {"POST", "/api/admin/plans/vip/pricing"},
		{"GET", "/api/admin/payments"}, {"GET", "/api/admin/payments/1"}, {"GET", "/api/admin/panel-user-search?query=ivan"}, {"GET", "/api/admin/pay-access?place=tg"}, {"POST", "/api/admin/pay-access"}, {"GET", "/api/admin/legal"}, {"POST", "/api/admin/legal"}, {"POST", "/api/admin/legal/reset-consent"}, {"GET", "/api/admin/trial"}, {"POST", "/api/admin/trial"}, {"GET", "/api/admin/broadcast"}, {"POST", "/api/admin/broadcast/preview"}, {"POST", "/api/admin/broadcast/start"}, {"POST", "/api/admin/broadcast/stop"},
		{"GET", "/api/admin/analytics"}, {"GET", "/api/admin/analytics/period?from=2026-01-01&to=2026-01-02"}, {"POST", "/api/admin/plans/test/move"}, {"GET", "/api/admin/trial/squads"}, {"POST", "/api/admin/trial/squads"},
		{"GET", "/api/admin/plans/test/access"}, {"POST", "/api/admin/plans/test/access"}, {"POST", "/api/admin/plans/test/squads"}, {"POST", "/api/admin/plans/test/addsub"}, {"GET", "/api/admin/addsub"}, {"POST", "/api/admin/addsub"},
		{"GET", "/api/admin/addsub/sync"}, {"POST", "/api/admin/addsub/sync"},
		{"POST", "/api/admin/plans/test/traffic"},
		{"GET", "/api/admin/plans/test/export"}, {"POST", "/api/admin/plans/import/preview"}, {"POST", "/api/admin/plans/import/commit"},
		{"GET", "/api/admin/wallet"}, {"POST", "/api/admin/wallet"},
		{"GET", "/api/admin/users/123/payments"},
		{"POST", "/api/admin/users/123/cabinet"},
		{"GET", "/api/admin/dashboard"}, {"GET", "/api/admin/system-status"},
		{"GET", "/api/admin/client-preview"}, {"GET", "/api/admin/client-preview/image"},
		{"GET", "/api/admin/database"}, {"POST", "/api/admin/database"},
		{"POST", "/api/admin/reconfigure"},
		{"GET", "/api/admin/panel-log"}, {"POST", "/api/admin/panel-log/clear"},
		{"GET", "/api/admin/payment-log?query=1"},
		{"POST", "/api/admin/payment-log/export"},
		{"GET", "/api/admin/payment-log/errors"},
		{"POST", "/api/admin/payment-log/errors/export?days=7"},
		{"GET", "/api/admin/updates"}, {"POST", "/api/admin/updates"},
		{"GET", "/api/admin/updates/check"},
		{"POST", "/api/admin/updates/start"},
		{"GET", "/api/admin/miniapp"}, {"POST", "/api/admin/miniapp"},
		{"GET", "/api/admin/user-cabinet"}, {"POST", "/api/admin/user-cabinet"},
		{"POST", "/api/admin/user-cabinet/revoke"},
		{"GET", "/api/admin/backup"}, {"POST", "/api/admin/backup"},
		{"POST", "/api/admin/backup/download"},
		{"POST", "/api/admin/backup/send"},
		{"POST", "/api/admin/backup/destination"},
		{"POST", "/api/admin/backup/restore/preview"}, {"POST", "/api/admin/backup/restore/apply"}, {"POST", "/api/admin/backup/restore/autopay"},
		{"GET", "/api/admin/moynalog"}, {"POST", "/api/admin/moynalog"},
		{"GET", "/api/admin/web-ui"}, {"POST", "/api/admin/web-ui"},
		{"POST", "/api/admin/web-ui/logo/light"},
		{"GET", "/api/admin/torrent"}, {"POST", "/api/admin/torrent"}, {"GET", "/api/admin/torrent/reports"}, {"GET", "/api/admin/torrent/counts"},
		{"POST", "/api/admin/torrent/actions/unblock"}, {"POST", "/api/admin/torrent/actions/ignore"},
		{"POST", "/api/admin/torrent/text"}, {"POST", "/api/admin/torrent/test"},
		{"GET", "/api/admin/mail"}, {"POST", "/api/admin/mail"},
		{"POST", "/api/admin/mail/test"},
		{"GET", "/api/admin/texts"}, {"POST", "/api/admin/texts"},
		{"GET", "/api/admin/p2p/settings"}, {"POST", "/api/admin/p2p/settings"},
		{"GET", "/api/admin/webhook"}, {"GET", "/api/admin/webhook/guide"}, {"POST", "/api/admin/webhook"}, {"POST", "/api/admin/gateways/heleket/probe"},
		{"POST", "/api/admin/webhook/apply"},
		{"GET", "/api/admin/panel"}, {"GET", "/api/admin/panel/check"}, {"POST", "/api/admin/panel"},
		{"POST", "/api/admin/panel/subdomain"},
		{"GET", "/api/admin/tribute/links"}, {"POST", "/api/admin/tribute/links"},
		{"GET", "/api/admin/tribute/subscriptions"},
		{"GET", "/api/admin/stars"}, {"POST", "/api/admin/stars"},
		{"GET", "/api/admin/stars/refunds"}, {"POST", "/api/admin/stars/refunds"},
		{"POST", "/api/admin/rsimport/preview"}, {"POST", "/api/admin/rsimport/apply"},
		{"GET", "/api/admin/audit"},
		{"GET", "/api/admin/welcome"}, {"POST", "/api/admin/welcome"},
		{"POST", "/api/admin/welcome/image"},
		{"GET", "/api/admin/banners"}, {"GET", "/api/admin/banners/buy_subscription/image"}, {"POST", "/api/admin/banners/buy_subscription/image"}, {"POST", "/api/admin/banners/buy_subscription/reset"},
		{"GET", "/api/admin/emojis"}, {"POST", "/api/admin/emojis"},
		{"GET", "/api/admin/p2p"}, {"GET", "/api/admin/p2p/1/receipt"}, {"POST", "/api/admin/p2p/1/approve"}, {"POST", "/api/admin/p2p/1/reject"}, {"POST", "/api/admin/p2p/1/amount"},
		{"GET", "/api/admin/referral"}, {"POST", "/api/admin/referral"}, {"GET", "/api/admin/reminders"}, {"POST", "/api/admin/reminders"}, {"GET", "/api/admin/devices"}, {"POST", "/api/admin/devices"},
		{"GET", "/api/admin/contacts"}, {"POST", "/api/admin/contacts"}, {"GET", "/api/admin/access-mode"}, {"POST", "/api/admin/access-mode"}, {"GET", "/api/admin/whitelist"},
		{"POST", "/api/admin/whitelist/add"}, {"POST", "/api/admin/whitelist/clear"}, {"POST", "/api/admin/whitelist/123/remove"}, {"GET", "/api/admin/invites"},
		{"POST", "/api/admin/invites"}, {"POST", "/api/admin/invites/abc/revoke"}, {"GET", "/api/admin/invites/abc/uses"},
		{"GET", "/api/admin/gateways/yookassa"}, {"POST", "/api/admin/gateways/yookassa"},
		{"GET", "/api/admin/yoomoney"}, {"POST", "/api/admin/yoomoney"}, {"POST", "/api/admin/yoomoney/auth-url"}, {"POST", "/api/admin/yoomoney/verify"},
	}
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, route := range routes {
		listed[route.method+" "+strings.SplitN(route.path, "?", 2)[0]] = true
	}
	public := map[string]bool{"GET /api/admin/config": true, "GET /api/admin/auth/csrf": true, "POST /api/admin/auth/password": true, "POST /api/admin/auth/telegram": true}
	samples := strings.NewReplacer("{id}", "1", "{code}", "vip", "{key}", "buy_subscription", "{kind}", "yookassa", "{variant}", "light", "{action}", "unblock")
	for _, m := range regexp.MustCompile(`HandleFunc\("([A-Z]+) (/api/admin[^"]*)"`).FindAllStringSubmatch(string(src), -1) {
		route := m[1] + " " + m[2]
		path := samples.Replace(m[2])
		if public[route] || listed[m[1]+" "+path] {
			continue
		}
		listed[m[1]+" "+path] = true
		routes = append(routes, struct{ method, path string }{m[1], path})
	}
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := session.Result().Cookies()[0]
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			r := httptest.NewRequest(route.method, "https://example.test"+route.path, strings.NewReader(`{}`))
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
			w := httptest.NewRecorder()
			s.mux().ServeHTTP(w, r)
			if w.Code != http.StatusUnauthorized && w.Code != http.StatusForbidden {
				t.Fatalf("unauthenticated got %d", w.Code)
			}
			if route.method == http.MethodPost {
				r = httptest.NewRequest(route.method, "https://example.test"+route.path, strings.NewReader(`{}`))
				r.AddCookie(cookie)
				r.Header.Set("Origin", "https://example.test")
				r.Header.Set("X-Admin-Request", "1")
				w = httptest.NewRecorder()
				s.mux().ServeHTTP(w, r)
				if w.Code != http.StatusForbidden {
					t.Fatalf("missing CSRF got %d", w.Code)
				}
			}
		})
	}
}

func TestAdminPasswordFailuresAreLimitedPerAccount(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("correct-horse-battery"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true, Login: "admin", PasswordHash: string(hash)}, id: 42}
	s := newServer(nil, p)
	login := func(password, forwarded string, reuse *http.Request) (*httptest.ResponseRecorder, *http.Request) {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/auth/password", strings.NewReader(`{"login":"admin","password":"`+password+`"}`))
		r.RemoteAddr = "172.17.0.1:4000"
		r.Header.Set("X-Forwarded-For", forwarded)
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		if reuse != nil {
			for _, c := range reuse.Cookies() {
				r.AddCookie(c)
			}
			r.Header.Set("X-Admin-CSRF", reuse.Header.Get("X-Admin-CSRF"))
		} else {
			setAdminTestCSRF(s, r)
		}
		w := httptest.NewRecorder()
		s.handleAdminPassword(w, r)
		return w, r
	}
	w, first := login("wrong", "203.0.113.1", nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password: %d", w.Code)
	}
	if w, _ = login("correct-horse-battery", "203.0.113.1", first); w.Code != http.StatusForbidden {
		t.Fatalf("preauth reused after a failed attempt: %d", w.Code)
	}
	for i := 2; i <= adminLoginFailHits; i++ {
		if w, _ = login("wrong", "203.0.113."+strconv.Itoa(i), nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, w.Code)
		}
	}
	if w, _ = login("correct-horse-battery", "198.51.100.7", nil); w.Code != http.StatusTooManyRequests {
		t.Fatalf("limit bypassed by a new forwarded address: %d", w.Code)
	}
}

func TestAdminPreauthFloodDoesNotBlockLogin(t *testing.T) {
	p := &adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}
	s := newServer(nil, p)
	for i := 0; i < 300; i++ {
		w := httptest.NewRecorder()
		s.handleAdminCSRF(w, httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/auth/csrf", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("challenge %d: %d", i, w.Code)
		}
	}
	r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/auth/password", nil)
	r.Header.Set("Origin", "https://example.test")
	r.Header.Set("X-Admin-Request", "1")
	setAdminTestCSRF(s, r)
	if !s.adminRequestSafe(r) || len(s.adminPreauth) > 256 {
		t.Fatalf("fresh challenge rejected, stored=%d", len(s.adminPreauth))
	}
}
