package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type adminClientPreviewFixture struct {
	adminTestProvider
	plansCalled int
}

func (*adminClientPreviewFixture) AdminWebClientPreview(context.Context) (model.AdminClientPreview, error) {
	return model.AdminClientPreview{Caption: "Home preview"}, nil
}

func (p *adminClientPreviewFixture) AdminWebClientPreviewPlans(context.Context) (model.AdminClientPreviewPlans, error) {
	p.plansCalled++
	return model.AdminClientPreviewPlans{Items: []model.AdminClientPreviewPlan{{Title: "Fixture plan"}}}, nil
}

func (*adminClientPreviewFixture) AdminWebClientPreviewImage(context.Context) ([]byte, error) {
	return nil, nil
}

func TestAdminClientPreviewOnlyAcceptsReadOnlyViews(t *testing.T) {
	p := &adminClientPreviewFixture{adminTestProvider: adminTestProvider{
		cfg: model.AdminCabinetConfig{Enabled: true}, id: 42,
	}}
	s := newServer(nil, p)
	login := httptest.NewRecorder()
	if err := s.newAdminSession(login, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := login.Result().Cookies()[0]
	for _, tc := range []struct {
		method, query, contains string
		session                 bool
		status                  int
	}{
		{http.MethodGet, "", "Home preview", true, http.StatusOK},
		{http.MethodGet, "?view=plans", "Fixture plan", true, http.StatusOK},
		{http.MethodGet, "?view=plans", "", false, http.StatusUnauthorized},
		{http.MethodGet, "?view=plans&user_id=99", "", true, http.StatusBadRequest},
		{http.MethodGet, "?view=purchase", "", true, http.StatusBadRequest},
		{http.MethodGet, "?view=plans&view=plans", "", true, http.StatusBadRequest},
		{http.MethodPost, "?view=plans", "", true, http.StatusMethodNotAllowed},
	} {
		req := httptest.NewRequest(tc.method, "https://example.test/api/admin/client-preview"+tc.query, nil)
		if tc.session {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		s.mux().ServeHTTP(res, req)
		if res.Code != tc.status || (tc.contains != "" && !strings.Contains(res.Body.String(), tc.contains)) {
			t.Errorf("%s %s: got %d %s, want %d %q", tc.method, tc.query, res.Code, res.Body.String(), tc.status, tc.contains)
		}
	}
	if p.plansCalled != 1 {
		t.Fatalf("plan preview called %d times, want 1", p.plansCalled)
	}
}
