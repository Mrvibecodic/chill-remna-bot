package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type unlinkPartialProvider struct {
	unlinkTestProvider
}

func (p *unlinkPartialProvider) AdminWebUnlink(context.Context, int64, string) error {
	return model.ErrPanelUnlinkPartial
}

// Учётка отвязана в панели, а срок в боте не стёрт: ответ — частичный
// успех, а не общий отказ «операция не выполнена».
func TestAdminUnlinkReportsLocalExpiryFailureAsPartial(t *testing.T) {
	p := &unlinkPartialProvider{unlinkTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/users/42/unlink", strings.NewReader(`{"ref":"ref-5","confirm":true}`))
	r.AddCookie(w.Result().Cookies()[0])
	r.Header.Set("Origin", "https://example.test")
	r.Header.Set("X-Admin-Request", "1")
	setAdminTestCSRF(s, r)
	w = httptest.NewRecorder()
	s.mux().ServeHTTP(w, r)
	var body struct{ OK, Partial bool }
	if w.Code != http.StatusMultiStatus || json.Unmarshal(w.Body.Bytes(), &body) != nil || !body.OK || !body.Partial {
		t.Fatalf("ответ %d %s", w.Code, w.Body.String())
	}
}
