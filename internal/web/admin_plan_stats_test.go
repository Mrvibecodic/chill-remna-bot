package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type planStatsTestProvider struct {
	adminTestProvider
	statsErr error
}

func (*planStatsTestProvider) AdminWebPlans(context.Context) ([]model.Plan, error) {
	return []model.Plan{{Code: "vip", Name: "VIP"}}, nil
}

func (p *planStatsTestProvider) AdminWebPlanStats(context.Context) (map[string]model.PlanUserStats, error) {
	if p.statsErr != nil {
		return nil, p.statsErr
	}
	return map[string]model.PlanUserStats{"vip": {Users: 3, Paid: 2, Granted: 1}}, nil
}

func (*planStatsTestProvider) AdminWebSetPlanEnabled(context.Context, string, bool) error { return nil }

// Список тарифов несёт счётчики пользователей, а их сбой не ломает список.
func TestAdminPlansCarryUserStats(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
		bad  string
	}{
		{nil, `"stats":{"vip":{"users":3,"paid":2,"granted":1}}`, ""},
		{errors.New("db down"), `"items":[`, `"stats"`},
	} {
		p := &planStatsTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}, statsErr: tc.err}
		s := newServer(nil, p)
		session := httptest.NewRecorder()
		if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/plans", nil)
		r.AddCookie(session.Result().Cookies()[0])
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(body, tc.want) || (tc.bad != "" && strings.Contains(body, tc.bad)) {
			t.Errorf("stats err=%v: %d %s", tc.err, w.Code, body)
		}
	}
}
