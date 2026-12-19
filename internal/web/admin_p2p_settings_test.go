package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type p2pSettingsTestProvider struct {
	adminTestProvider
	calls    int
	settings model.AdminWebP2PSettings
}

func (*p2pSettingsTestProvider) AdminWebP2PSettings() model.AdminWebP2PSettings {
	return model.AdminWebP2PSettings{}
}
func (p *p2pSettingsTestProvider) AdminWebSetP2PSettings(_ context.Context, q model.AdminWebP2PSettings) error {
	p.calls++
	p.settings = q
	return nil
}

func TestAdminP2PSettingsCurrencyAndProtection(t *testing.T) {
	p := &p2pSettingsTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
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
		{`{"enabled":true,"open_for_all":false,"rotate":false,"cards":[],"currency":"RUB"}`, false, 403},
		{`{"enabled":true,"open_for_all":false,"rotate":false,"cards":[],"currency":"RUB","unknown":1}`, true, 400},
		{`{"enabled":true,"open_for_all":false,"rotate":false,"cards":[],"currency":"RUB"}`, true, 200},
	} {
		r := httptest.NewRequest("POST", "https://example.test/api/admin/p2p/settings", strings.NewReader(tc.body))
		r.AddCookie(cookie)
		if tc.safe {
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			setAdminTestCSRF(s, r)
		}
		w = httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
	}
	if p.calls != 1 || p.settings.Currency == nil || *p.settings.Currency != "RUB" {
		t.Fatalf("settings: %+v", p.settings)
	}
}
