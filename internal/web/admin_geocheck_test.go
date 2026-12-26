package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type geoReputationProvider struct {
	adminTestProvider
	adminGeoCheckProvider
	err error
}

func (p *geoReputationProvider) AdminWebGeoReputation(ctx context.Context) (model.AdminGeoReputation, error) {
	return model.AdminGeoReputation{Nodes: []model.AdminGeoReputationNode{{UUID: "n1", Name: i18n.ContextLanguage(ctx, "ru"), Points: []model.AdminGeoPoint{}}}}, p.err
}

// История репутации с адресами нод — только администратору.
func TestAdminGeoReputationRoute(t *testing.T) {
	p := &geoReputationProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	get := func(login bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/geocheck/reputation", nil)
		if login {
			r.AddCookie(session.Result().Cookies()[0])
		}
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		return w
	}
	if w := get(true); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `{"nodes":[{"uuid":"n1","name":"ru","points":[]}]}`) {
		t.Fatalf("ответ: %d %s", w.Code, w.Body)
	}
	if w := get(false); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "n1") {
		t.Fatalf("без входа: %d %s", w.Code, w.Body)
	}
	p.err = errors.New("нет связи")
	if w := get(true); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("сбой: %d", w.Code)
	}
}
