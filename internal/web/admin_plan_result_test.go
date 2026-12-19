package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type planResultTestProvider struct {
	adminTestProvider
}

func (*planResultTestProvider) AdminWebPlanAccess(context.Context, string) (model.AdminWebPlanAccess, error) {
	return model.AdminWebPlanAccess{}, nil
}

func (*planResultTestProvider) AdminWebSetPlanAccessMode(context.Context, string, string, bool) error {
	return model.ErrPlanChangePartial
}

func (*planResultTestProvider) AdminWebSetPlanAccessEntry(context.Context, string, string, bool) error {
	return nil
}

func (*planResultTestProvider) AdminWebPlanExport(context.Context, string) ([]byte, error) {
	return nil, nil
}

func (*planResultTestProvider) AdminWebPlanImportPreview(context.Context, []byte, string) (model.AdminWebPlanImportPreview, error) {
	return model.AdminWebPlanImportPreview{}, nil
}

func (*planResultTestProvider) AdminWebPlanImportCommit(context.Context, string, string) error {
	return model.ErrPlanChangePartial
}

func TestAdminPlanRoutesReportPartialResult(t *testing.T) {
	p := &planResultTestProvider{adminTestProvider: adminTestProvider{
		cfg: model.AdminCabinetConfig{Enabled: true}, id: 42,
	}}
	s := newServer(nil, p)
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := session.Result().Cookies()[0]
	for _, op := range []struct {
		path string
		body string
	}{
		{"/api/admin/plans/plan/access", `{"mode":"all","confirm":true}`},
		{"/api/admin/plans/import/commit", `{"nonce":"0123456789abcdef0123456789abcdef","confirm":true}`},
	} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test"+op.path, strings.NewReader(op.body))
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		r.AddCookie(cookie)
		setAdminTestCSRF(s, r)
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != http.StatusMultiStatus || !strings.Contains(w.Body.String(), `"partial":true`) {
			t.Errorf("%s: %d %s", op.path, w.Code, w.Body.String())
		}
	}
}
