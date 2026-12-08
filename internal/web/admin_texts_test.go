package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type adminTextToolsProvider struct {
	adminTestProvider
	tested, reset string
}

func (*adminTextToolsProvider) AdminWebTexts(string, int) ([]model.AdminWebTextItem, int, string, error) {
	return []model.AdminWebTextItem{{Key: "buy.traffic", Default: "Default template"}}, 1, "en", nil
}

func (p *adminTextToolsProvider) AdminWebTextChange(_ context.Context, key, action, _, language string, _ bool) ([]string, error) {
	if language != "en" {
		return nil, model.ErrTextsLanguageChanged
	}
	if action == "test" {
		p.tested = key
	}
	return nil, nil
}

func (p *adminTextToolsProvider) AdminWebResetTexts(_ context.Context, language string) error {
	p.reset = language
	return nil
}

func TestAdminTextToolsRequireSessionAndConfirmedReset(t *testing.T) {
	p := &adminTextToolsProvider{adminTestProvider: adminTestProvider{
		cfg: model.AdminCabinetConfig{Enabled: true}, id: 42,
	}}
	s := newServer(nil, p)
	const address = "https://example.test/api/admin/texts"
	login := httptest.NewRecorder()
	if err := s.newAdminSession(login, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := login.Result().Cookies()[0]

	preview := httptest.NewRequest(http.MethodGet, address, nil)
	preview.AddCookie(cookie)
	w := httptest.NewRecorder()
	s.mux().ServeHTTP(w, preview)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"default":"Default template"`) || !strings.Contains(w.Body.String(), `"language":"en"`) {
		t.Fatalf("GET: %d %s", w.Code, w.Body.String())
	}

	const reset = `{"action":"reset_all","language":"en","confirm":true}`
	for _, tc := range []struct {
		body       string
		auth, csrf bool
		status     int
	}{
		{reset, false, true, http.StatusForbidden},
		{reset, true, false, http.StatusForbidden},
		{`{"action":"reset_all","language":"en"}`, true, true, http.StatusBadRequest},
		{`{"action":"reset_all","language":"es","confirm":true}`, true, true, http.StatusBadRequest},
		{`{"action":"test","key":"buy.traffic","chat_id":999}`, true, true, http.StatusBadRequest},
		{`{"action":"test","key":"buy.traffic","language":"en"}`, true, false, http.StatusForbidden},
		{`{"action":"save","key":"buy.traffic","text":"x","language":"ru"}`, true, true, http.StatusConflict},
		{`{"action":"test","key":"buy.traffic","language":"en"}`, true, true, http.StatusOK},
		{reset, true, true, http.StatusOK},
	} {
		r := httptest.NewRequest(http.MethodPost, address, strings.NewReader(tc.body))
		if tc.auth {
			r.AddCookie(cookie)
		}
		if tc.csrf {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: got %d %s, want %d", tc.body, w.Code, w.Body.String(), tc.status)
		}
	}
	if p.tested != "buy.traffic" || p.reset != "en" {
		t.Fatalf("provider calls: test=%q reset=%q", p.tested, p.reset)
	}
}
