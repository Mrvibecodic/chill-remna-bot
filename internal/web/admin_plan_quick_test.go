package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type adminBasePlanQuickTestProvider struct {
	adminTestProvider
	calls       int
	months      int
	price       string
	trafficGB   int
	deviceLimit int
}

func (p *adminBasePlanQuickTestProvider) AdminWebSetBasePlanQuick(_ context.Context, months int, price string, trafficGB, deviceLimit int) error {
	p.calls++
	p.months, p.price, p.trafficGB, p.deviceLimit = months, price, trafficGB, deviceLimit
	return nil
}

func TestAdminBasePlanQuickRequest(t *testing.T) {
	p := &adminBasePlanQuickTestProvider{adminTestProvider: adminTestProvider{
		cfg: model.AdminCabinetConfig{Enabled: true}, id: 42,
	}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	const body = `{"months":12,"price":"1000,50","traffic_gb":0,"device_limit":8}`
	for _, tc := range []struct {
		body       string
		auth, csrf bool
		status     int
	}{
		{body, false, true, http.StatusForbidden},
		{body, true, false, http.StatusForbidden},
		{`{"months":12,"price":"1000,50","device_limit":8}`, true, true, http.StatusBadRequest},
		{`{"months":12,"price":1000.50,"traffic_gb":0,"device_limit":8}`, true, true, http.StatusBadRequest},
		{`{"months":12,"price":"1000,50","traffic_gb":0,"device_limit":8,"plan":"other"}`, true, true, http.StatusBadRequest},
		{body, true, true, http.StatusOK},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/plans/base/quick", strings.NewReader(tc.body))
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
	if p.calls != 1 || p.months != 12 || p.price != "1000,50" || p.trafficGB != 0 || p.deviceLimit != 8 {
		t.Fatalf("received %d requests, last was (%d, %q, %d, %d)", p.calls, p.months, p.price, p.trafficGB, p.deviceLimit)
	}
}
