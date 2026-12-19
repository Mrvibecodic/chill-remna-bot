package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type userOpsTestProvider struct {
	adminTestProvider
	calls []string
	draft model.AdminBroadcastDraft
	err   error
}

func (p *userOpsTestProvider) call(name string) error {
	p.calls = append(p.calls, name)
	return p.err
}

func (p *userOpsTestProvider) AdminWebExtendUser(context.Context, int64, string, string, int) (string, error) {
	return "2030-01-11T00:00:00Z", p.call("extend")
}
func (p *userOpsTestProvider) AdminWebResetUserTraffic(context.Context, int64) error {
	return p.call("traffic")
}
func (p *userOpsTestProvider) AdminWebUserDevices(context.Context, int64) (model.AdminUserDevices, error) {
	return model.AdminUserDevices{}, p.call("devices")
}
func (p *userOpsTestProvider) AdminWebResetUserDevices(context.Context, int64) error {
	return p.call("devices-reset")
}
func (p *userOpsTestProvider) AdminWebMessageUser(context.Context, int64, string) (bool, error) {
	return true, p.call("message")
}
func (p *userOpsTestProvider) AdminWebSetUserBalance(context.Context, int64, int64, int64) error {
	return p.call("balance")
}
func (p *userOpsTestProvider) AdminWebBroadcastPreview(_ context.Context, d model.AdminBroadcastDraft, _ string) (model.AdminBroadcastPreview, error) {
	p.draft = d
	return model.AdminBroadcastPreview{Nonce: "n", Count: 2}, p.call("preview")
}
func (p *userOpsTestProvider) AdminWebBroadcastTest(_ context.Context, d model.AdminBroadcastDraft) (bool, error) {
	p.draft = d
	return false, p.call("test")
}
func (p *userOpsTestProvider) AdminWebBroadcastStart(context.Context, string, string) error {
	return p.err
}
func (p *userOpsTestProvider) AdminWebBroadcastStop() error { return p.err }
func (p *userOpsTestProvider) AdminWebBroadcastStatus() model.AdminBroadcastStatus {
	return model.AdminBroadcastStatus{}
}

func adminOpsServer(t *testing.T) (*userOpsTestProvider, func(path, contentType string, body io.Reader) *httptest.ResponseRecorder) {
	t.Helper()
	p := &userOpsTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	return p, func(path, contentType string, body io.Reader) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "https://example.test"+path, body)
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		r.Header.Set("Content-Type", contentType)
		r.AddCookie(session.Result().Cookies()[0])
		setAdminTestCSRF(s, r)
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		return w
	}
}

func TestAdminUserOpsEndpoints(t *testing.T) {
	p, post := adminOpsServer(t)
	for _, tc := range []struct {
		path, body string
		err        error
		status     int
		want, call string
	}{
		{"extend", `{"ref":"r","expected":"e","days":10,"confirm":true}`, nil, 200, `"expiry":"2030-01-11T00:00:00Z"`, "extend"},
		{"extend", `{"ref":"r","expected":"e","days":0,"confirm":true}`, nil, 400, "", ""},
		{"extend", `{"ref":"r","expected":"e","days":10}`, nil, 400, "", ""},
		{"extend", `{"ref":"r","expected":"e","days":10,"confirm":true}`, errors.New("x"), 409, "", "extend"},
		{"traffic-reset", `{"confirm":true}`, nil, 200, "", "traffic"},
		{"traffic-reset", `{}`, nil, 400, "", ""},
		{"devices/reset", `{"confirm":true}`, nil, 200, "", "devices-reset"},
		{"message", `{"text":"привет","confirm":true}`, nil, 200, `"plain":true`, "message"},
		{"message", `{"text":"привет"}`, nil, 400, "", ""},
		{"message", `{"text":"","confirm":true}`, model.MessageRefusal{Code: model.MessageTooLong, Limit: 4096}, 400, `"refused":"too_long"`, "message"},
		{"message", `{"text":"привет","confirm":true}`, model.ErrUserUnreachable, 409, `"unreachable":true`, "message"},
		{"balance", `{"expected_kopecks":"100","kopecks":"200","confirm":true}`, nil, 200, "", "balance"},
		{"balance", `{"expected_kopecks":"","kopecks":"200","confirm":true}`, nil, 400, "", ""},
		{"balance", `{"expected_kopecks":"100","kopecks":"200","confirm":true}`, model.ErrBalanceChanged, 409, `"changed":true`, "balance"},
	} {
		p.calls, p.err = nil, tc.err
		w := post("/api/admin/users/77/"+tc.path, "application/json", strings.NewReader(tc.body))
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) || strings.Join(p.calls, ",") != tc.call {
			t.Errorf("%s %s: %d %s, вызовы %v", tc.path, tc.body, w.Code, w.Body.String(), p.calls)
		}
	}
	if w := post("/api/admin/users/0/message", "application/json", strings.NewReader(`{"text":"x","confirm":true}`)); w.Code != http.StatusBadRequest {
		t.Errorf("нулевой номер: %d", w.Code)
	}
}

func TestAdminBroadcastForm(t *testing.T) {
	p, post := adminOpsServer(t)
	type part struct{ name, data string }
	send := func(path string, parts ...part) *httptest.ResponseRecorder {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		for _, f := range parts {
			w, err := form.CreateFormFile(f.name, f.name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = io.WriteString(w, f.data)
		}
		_ = form.Close()
		return post(path, form.FormDataContentType(), &body)
	}
	draft := part{"draft", `{"text":"` + strings.Repeat("я", 4000) + `","segments":["trial"],"button_text":"Канал","button_url":"https://t.me/x"}`}
	if w := send("/api/admin/broadcast/preview", draft, part{"image", "картинка"}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"count":2`) {
		t.Fatalf("предпросмотр: %d %s", w.Code, w.Body.String())
	}
	if len([]rune(p.draft.Text)) != 4000 || len(p.draft.Segments) != 1 || p.draft.ButtonText != "Канал" || string(p.draft.Image) != "картинка" {
		t.Fatalf("форма прочитана не целиком: %+v", p.draft.Segments)
	}
	if w := send("/api/admin/broadcast/test", draft); w.Code != http.StatusOK || p.draft.Image != nil {
		t.Fatalf("тест: %d", w.Code)
	}
	p.calls = nil
	for name, parts := range map[string][]part{
		"без текста":        {{"image", "x"}},
		"лишнее поле":       {draft, {"other", "x"}},
		"повтор поля":       {draft, draft},
		"чужой ключ в JSON": {{"draft", `{"text":"x","admin":1}`}},
	} {
		if w := send("/api/admin/broadcast/preview", parts...); w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if w := send("/api/admin/broadcast/preview", draft, part{"image", strings.Repeat("x", adminBroadcastImage+1)}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), model.MessageBadImage) {
		t.Errorf("большая картинка: %d %s", w.Code, w.Body.String())
	}
	if len(p.calls) != 0 {
		t.Errorf("негодная форма дошла до бота: %v", p.calls)
	}
}
