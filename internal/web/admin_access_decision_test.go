package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type accessDecisionTestProvider struct {
	adminTestProvider
	pending map[string]string // kind -> requested_at
	decided []string
}

func (p *accessDecisionTestProvider) AdminWebDecideAccessRequest(_ context.Context, kind string, uid int64, requestedAt string, approve bool) error {
	if p.pending[kind] != requestedAt || uid != 77 {
		return model.ErrAccessRequestDecided
	}
	delete(p.pending, kind)
	p.decided = append(p.decided, kind)
	return nil
}

// Старая карточка заявки не перезаписывает решение, принятое после её показа.
func TestAdminAccessDecisionRejectsStaleCard(t *testing.T) {
	p := &accessDecisionTestProvider{
		adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42},
		pending:           map[string]string{"cabinet": "2026-12-07T10:00:00Z"},
	}
	s := newServer(nil, p)
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := session.Result().Cookies()[0]
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"kind":"cabinet","user_id":"77","approve":true}`, http.StatusBadRequest},
		{`{"kind":"other","user_id":"77","requested_at":"2026-12-07T10:00:00Z","approve":true}`, http.StatusBadRequest},
		{`{"kind":"cabinet","user_id":"77","requested_at":"2026-12-07T10:00:00Z","approve":true}`, http.StatusOK},
		{`{"kind":"cabinet","user_id":"77","requested_at":"2026-12-07T10:00:00Z","approve":false}`, http.StatusConflict},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/access-requests/decide", strings.NewReader(tc.body))
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		r.AddCookie(cookie)
		setAdminTestCSRF(s, r)
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.body, w.Code, w.Body.String())
		}
		if tc.status == http.StatusConflict && !strings.Contains(w.Body.String(), `"decided":true`) {
			t.Fatalf("conflict without decided flag: %s", w.Body.String())
		}
	}
	if len(p.decided) != 1 {
		t.Fatalf("decisions applied: %v", p.decided)
	}
}
