package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type whitelistResultProvider struct {
	adminTestProvider
	err error
}

func (*whitelistResultProvider) AdminWebWhitelist(context.Context, int) ([]model.AdminWebUser, []string, int, error) {
	return nil, nil, 0, nil
}

func (p *whitelistResultProvider) AdminWebWhitelistAdd(context.Context, string) (int, error) {
	return 2, p.err
}

func (p *whitelistResultProvider) AdminWebWhitelistClear(context.Context) (int64, error) {
	return 2, p.err
}

func (p *whitelistResultProvider) AdminWebWhitelistRemoveID(context.Context, int64) error {
	return p.err
}

func (*whitelistResultProvider) AdminWebUserDetail(context.Context, int64) (model.AdminWebUserDetail, error) {
	return model.AdminWebUserDetail{}, nil
}

func (p *whitelistResultProvider) AdminWebSetWhitelist(context.Context, int64, bool) error {
	return p.err
}

func (*whitelistResultProvider) AdminWebSetP2PApproval(context.Context, int64, bool) error {
	return nil
}

func (*whitelistResultProvider) AdminWebSetCabinetApproval(context.Context, int64, bool) error {
	return nil
}

func TestAdminWhitelistMutationsReturnExplicitPartialResult(t *testing.T) {
	p := &whitelistResultProvider{adminTestProvider: adminTestProvider{
		cfg: model.AdminCabinetConfig{Enabled: true}, id: 42,
	}}
	s := newServer(nil, p)
	w := httptest.NewRecorder()
	if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := w.Result().Cookies()[0]
	private := errors.New("fixture private storage detail")
	for _, op := range []struct {
		path  string
		body  string
		count bool
	}{
		{"/api/admin/whitelist/add", `{"ids":"10 20 invalid"}`, true},
		{"/api/admin/whitelist/clear", `{"confirm":true}`, true},
		{"/api/admin/whitelist/10/remove", `{}`, false},
		{"/api/admin/users/10/whitelist", `{"enabled":false}`, false},
	} {
		for _, scenario := range []struct {
			status int
			err    error
			csrf   bool
		}{
			{http.StatusOK, nil, true},
			{http.StatusMultiStatus, errors.Join(model.ErrWhitelistPartial, private), true},
			{http.StatusConflict, private, true},
			{http.StatusForbidden, nil, false},
		} {
			p.err = scenario.err
			r := httptest.NewRequest(http.MethodPost, "https://example.test"+op.path, strings.NewReader(op.body))
			r.AddCookie(cookie)
			if scenario.csrf {
				r.Header.Set("Origin", "https://example.test")
				r.Header.Set("X-Admin-Request", "1")
				setAdminTestCSRF(s, r)
			}
			w := httptest.NewRecorder()
			s.mux().ServeHTTP(w, r)
			if w.Code != scenario.status || strings.Contains(w.Body.String(), private.Error()) {
				t.Errorf("%s: got %d %s, want %d and sanitized response", op.path, w.Code, w.Body.String(), scenario.status)
			}
			if scenario.status == http.StatusMultiStatus {
				var result struct {
					Partial bool `json:"partial"`
					Count   *int `json:"count"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || !result.Partial ||
					(op.count && (result.Count == nil || *result.Count != 2)) || (!op.count && result.Count != nil) {
					t.Errorf("%s: unexpected partial response %s", op.path, w.Body.String())
				}
			}
		}
	}
}
