package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type trafficTestProvider struct {
	adminTestProvider
	calls               int
	uid, expected, next int64
}

func (*trafficTestProvider) AdminWebUserTrafficPreview(context.Context, int64) (string, string, error) {
	return "account", "9007199254740993", nil
}
func (p *trafficTestProvider) AdminWebSetUserTraffic(_ context.Context, uid int64, ref string, expected, next int64) error {
	p.calls++
	p.uid, p.expected, p.next = uid, expected, next
	return nil
}

func TestAdminUserTrafficProtectionAndPrecision(t *testing.T) {
	p := &trafficTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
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
		{"GET", "", false, false, 401},
		{"GET", "", true, false, 200},
		{"POST", `{"ref":"account","expected_bytes":"9007199254740993","limit_bytes":"9007199254740994","confirm":true}`, true, false, 403},
		{"POST", `{"ref":"account","expected_bytes":"1","limit_bytes":"2","confirm":false}`, true, true, 400},
		{"POST", `{"ref":"account","expected_bytes":"1","limit_bytes":"-1","confirm":true}`, true, true, 400},
		{"POST", `{"ref":"account","expected_bytes":"1","limit_bytes":"2","confirm":true,"extra":1}`, true, true, 400},
		{"POST", `{"ref":"account","expected_bytes":"9007199254740993","limit_bytes":"9007199254740994","confirm":true}`, true, true, 200},
	} {
		r := httptest.NewRequest(tc.method, "https://example.test/api/admin/users/-42/traffic-limit", strings.NewReader(tc.body))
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
		if tc.method == "GET" && tc.auth && !strings.Contains(w.Body.String(), `"limit_bytes":"9007199254740993"`) {
			t.Fatal(w.Body.String())
		}
	}
	if p.calls != 1 || p.uid != -42 || p.expected != 9007199254740993 || p.next != 9007199254740994 {
		t.Fatalf("unexpected request: %+v", p)
	}
}
