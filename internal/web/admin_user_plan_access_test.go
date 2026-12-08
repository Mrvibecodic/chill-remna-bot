package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type userPlanAccessTestProvider struct {
	adminTestProvider
	calls int
	uid   int64
}

func (*userPlanAccessTestProvider) AdminWebUserPlanAccess(context.Context, int64) ([]model.AdminUserPlanAccess, error) {
	return []model.AdminUserPlanAccess{}, nil
}
func (p *userPlanAccessTestProvider) AdminWebSetUserPlanAccess(_ context.Context, uid int64, _ string, _ bool) error {
	p.calls++
	p.uid = uid
	return nil
}

func TestAdminUserPlanAccessProtection(t *testing.T) {
	p := &userPlanAccessTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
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
		{"GET", "", false, false, 403}, {"GET", "", true, false, 200},
		{"POST", `{"code":"vip","enabled":true}`, true, false, 403},
		{"POST", `{"code":"vip"}`, true, true, 400},
		{"POST", `{"code":"vip","enabled":true,"extra":1}`, true, true, 400},
		{"POST", `{"code":"vip","enabled":true}`, true, true, 200},
	} {
		r := httptest.NewRequest(tc.method, "https://example.test/api/admin/users/-33/plan-access", strings.NewReader(tc.body))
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
	if p.calls != 1 || p.uid != -33 {
		t.Fatalf("calls=%d uid=%d", p.calls, p.uid)
	}
}
