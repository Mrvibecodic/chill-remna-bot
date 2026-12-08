package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type welcomeFormatTestProvider struct {
	adminTestProvider
	calls int
	err   error
}

func (*welcomeFormatTestProvider) AdminWebWelcome() model.AdminWebWelcome {
	return model.AdminWebWelcome{}
}
func (*welcomeFormatTestProvider) AdminWebUploadWelcome(context.Context, []byte) error { return nil }
func (*welcomeFormatTestProvider) AdminWebSetWelcome(context.Context, string, string) error {
	return nil
}

func (p *welcomeFormatTestProvider) AdminWebSetWelcomeFormatted(_ context.Context, value, revision string, entities []model.AdminWelcomeEntity) error {
	p.calls++
	if value != "😀test" || len(revision) != 64 || len(entities) != 1 || entities[0].Offset != 2 || entities[0].Original == nil || *entities[0].Original != 0 {
		return model.ErrAdminWelcomeChanged
	}
	return p.err
}

func TestAdminWelcomeFormattingAuthAndConflict(t *testing.T) {
	p := &welcomeFormatTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	body := "{\"field\":\"text\",\"value\":\"😀test\",\"confirm\":true,\"revision\":\"" + strings.Repeat("a", 64) + "\",\"entities\":[{\"type\":\"bold\",\"offset\":2,\"length\":4,\"original\":0}]}"
	for _, test := range []struct {
		name        string
		body        string
		csrf        bool
		providerErr error
		code, calls int
	}{
		{"csrf", body, false, nil, http.StatusForbidden, 0},
		{"confirmed", strings.Replace(body, "\"confirm\":true", "\"confirm\":false", 1), true, nil, http.StatusBadRequest, 0},
		{"wrong-field", strings.Replace(body, "\"field\":\"text\"", "\"field\":\"image_url\"", 1), true, nil, http.StatusBadRequest, 0},
		{"conflict", body, true, model.ErrAdminWelcomeChanged, http.StatusConflict, 1},
		{"save", body, true, nil, http.StatusOK, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			p.err = test.providerErr
			req := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/welcome", strings.NewReader(test.body))
			req.AddCookie(cookie)
			req.Header.Set("Origin", "https://example.test")
			req.Header.Set("X-Admin-Request", "1")
			if test.csrf {
				setAdminTestCSRF(s, req)
			}
			w := httptest.NewRecorder()
			s.mux().ServeHTTP(w, req)
			if w.Code != test.code || p.calls != test.calls {
				t.Fatalf("status %d calls %d: %s", w.Code, p.calls, w.Body.String())
			}
		})
	}
}
