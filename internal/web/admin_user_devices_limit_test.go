package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type deviceLimitTestProvider struct {
	adminTestProvider
	calls int
}

func (*deviceLimitTestProvider) AdminWebUserDeviceLimitPreview(context.Context, int64) (string, string, error) {
	return "ref", "default", nil
}
func (p *deviceLimitTestProvider) AdminWebSetUserDeviceLimit(_ context.Context, _ int64, _, _, _ string) error {
	p.calls++
	return nil
}
func TestAdminUserDeviceLimitProtection(t *testing.T) {
	p := &deviceLimitTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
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
		{"POST", `{"ref":"ref","expected":"default","limit":"0","confirm":true}`, true, false, 403},
		{"POST", `{"ref":"ref","expected":"default","limit":"0","confirm":false}`, true, true, 400},
		{"POST", `{"ref":"ref","expected":"default","limit":"0","confirm":true,"other":1}`, true, true, 400},
		{"POST", `{"ref":"ref","expected":"default","limit":"0","confirm":true}`, true, true, 200},
	} {
		r := httptest.NewRequest(tc.method, "https://example.test/api/admin/users/-42/device-limit", strings.NewReader(tc.body))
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
			t.Fatalf("%s: %d %s", tc.body, w.Code, w.Body.String())
		}
	}
	if p.calls != 1 {
		t.Fatalf("calls=%d", p.calls)
	}
}
