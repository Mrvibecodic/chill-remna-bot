package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type insightsTestProvider struct {
	adminTestProvider
	lastLang  string
	lastQuery model.AdminUsersQuery
	lastAudit model.AdminAuditFilter
}

func (p *insightsTestProvider) AdminWebUsersList(ctx context.Context, q model.AdminUsersQuery) ([]model.AdminWebUser, int, error) {
	p.lastLang, p.lastQuery = i18n.ContextLanguage(ctx, ""), q
	switch q.Sort {
	case "bad":
		return nil, 0, model.ErrAdminBadQuery
	case "down":
		return nil, 0, errors.New("storage down")
	}
	return nil, 0, nil
}

func (*insightsTestProvider) AdminWebUsersCSV(context.Context, model.AdminUsersQuery) ([]byte, int, int, error) {
	return nil, 0, 0, nil
}

func (p *insightsTestProvider) AdminWebAuditFiltered(_ context.Context, f model.AdminAuditFilter, _ int) ([]model.AdminAuditEntry, int, error) {
	p.lastAudit = f
	return nil, 0, nil
}

// Негодный отбор — ошибка запроса (400), сбой — 503; список получает язык
// страницы и весь отбор.
func TestAdminInsightQueries(t *testing.T) {
	p := &insightsTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	get := func(path string) int {
		r := httptest.NewRequest(http.MethodGet, "https://example.test"+path, nil)
		r.Header.Set("X-Admin-Language", "en")
		r.AddCookie(session.Result().Cookies()[0])
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		return w.Code
	}
	if code := get("/api/admin/users?query=a&filter=active&plan=pro&sort=new&page=2"); code != http.StatusOK {
		t.Fatalf("list: %d", code)
	}
	if want := (model.AdminUsersQuery{Query: "a", Filter: "active", Plan: "pro", Sort: "new", Page: 2}); p.lastQuery != want || p.lastLang != "en" {
		t.Fatalf("query %+v, lang %q", p.lastQuery, p.lastLang)
	}
	if code := get("/api/admin/users?sort=bad"); code != http.StatusBadRequest {
		t.Fatalf("bad query: %d", code)
	}
	if code := get("/api/admin/users?sort=down"); code != http.StatusServiceUnavailable {
		t.Fatalf("failure: %d", code)
	}
	if code := get("/api/admin/audit?source=web&user=7&actor=9&from=2026-12-01&to=2026-12-02"); code != http.StatusOK {
		t.Fatalf("audit: %d", code)
	}
	if want := (model.AdminAuditFilter{Source: "web", UserID: 7, ActorID: 9, From: "2026-12-01", To: "2026-12-02"}); p.lastAudit != want {
		t.Fatalf("audit filter: %+v", p.lastAudit)
	}
	if code := get("/api/admin/audit?user=x"); code != http.StatusBadRequest {
		t.Fatalf("audit bad user: %d", code)
	}
}
