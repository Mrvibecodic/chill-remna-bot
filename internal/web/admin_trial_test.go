package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type trialQuickTestProvider struct {
	adminTestProvider
	requests [][3]int
}

func (p *trialQuickTestProvider) AdminWebSetTrialQuick(_ context.Context, days, trafficGB, deviceLimit int) error {
	p.requests = append(p.requests, [3]int{days, trafficGB, deviceLimit})
	return nil
}

func TestAdminTrialQuickRequest(t *testing.T) {
	p := &trialQuickTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	const body = `{"days":7,"traffic_gb":0,"device_limit":3}`
	for _, tc := range []struct {
		body       string
		auth, csrf bool
		status     int
	}{
		{body, false, true, http.StatusForbidden},
		{body, true, false, http.StatusForbidden},
		{`{"days":7,"traffic_gb":0}`, true, true, http.StatusBadRequest},
		{`{"days":7,"traffic_gb":0,"device_limit":3,"enabled":false}`, true, true, http.StatusBadRequest},
		{body, true, true, http.StatusOK},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/trial/quick", strings.NewReader(tc.body))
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
			t.Fatalf("%s, auth=%t, csrf=%t: got %d %s, want %d", tc.body, tc.auth, tc.csrf, w.Code, w.Body.String(), tc.status)
		}
	}
	if len(p.requests) != 1 || p.requests[0] != [3]int{7, 0, 3} {
		t.Fatalf("requests delivered to provider: %v", p.requests)
	}
}
