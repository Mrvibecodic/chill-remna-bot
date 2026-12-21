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

type inviteAuditTestProvider struct {
	auditTestProvider
	editAction string
	editCode   string
}

func (*inviteAuditTestProvider) AdminWebInvites(context.Context) ([]model.Invite, error) {
	return nil, nil
}

func (*inviteAuditTestProvider) AdminWebCreateInvite(_ context.Context, days, uses int, _ string) (model.Invite, string, error) {
	if days < 0 || uses < 0 {
		return model.Invite{}, "", errors.New("invalid invite")
	}
	return model.Invite{Code: "123456789", MaxUses: uses}, "", nil
}

func (p *inviteAuditTestProvider) AdminWebEditInvite(_ context.Context, code, action string) error {
	p.editAction, p.editCode = action, code
	if code == "write-fails" {
		return errors.New("write failed")
	}
	return nil
}

func (*inviteAuditTestProvider) AdminWebInviteUses(context.Context, string, int) ([]model.InviteUse, int, error) {
	return nil, 0, nil
}

func TestAdminInviteAuditRecordsActionWithoutInviteCode(t *testing.T) {
	p := &inviteAuditTestProvider{auditTestProvider: auditTestProvider{
		adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42},
	}}
	s := newServer(nil, p)
	login := httptest.NewRecorder()
	if err := s.newAdminSession(login, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	endpoint := s.wrap(s.mux())
	const collection = "/api/admin/invites"
	for _, tc := range []struct {
		path, body, pattern, editAction, editCode string
		status                                    int
	}{
		{collection, `{"days":-1,"uses":3}`, collection, "", "", http.StatusBadRequest},
		{collection, `{"days":2,"uses":3}`, collection, "", "", http.StatusOK},
		{collection + "/123456789/revoke", `{"confirm":false}`, collection + "/{code}/revoke", "", "", http.StatusBadRequest},
		{collection + "/123456789/revoke", `{"confirm":true}`, collection + "/{code}/revoke", "revoke", "123456789", http.StatusOK},
		{collection + "/write-fails/delete", `{"confirm":true}`, collection + "/{code}/delete", "delete", "write-fails", http.StatusBadRequest},
		{collection + "/123456789/delete", `{"confirm":true}`, collection + "/{code}/delete", "delete", "123456789", http.StatusOK},
	} {
		p.action, p.target, p.status = "", "", 0
		p.editAction, p.editCode = "", ""
		r := httptest.NewRequest(http.MethodPost, "https://example.test"+tc.path, strings.NewReader(tc.body))
		r.AddCookie(login.Result().Cookies()[0])
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		setAdminTestCSRF(s, r)
		w := httptest.NewRecorder()
		endpoint.ServeHTTP(w, r)
		if w.Code != tc.status || p.action != "POST "+tc.pattern || p.target != "" || p.status != tc.status {
			t.Errorf("%s: HTTP %d; audit %q %q %d", tc.pattern, w.Code, p.action, p.target, p.status)
		}
		if p.editAction != tc.editAction || p.editCode != tc.editCode {
			t.Errorf("%s: unexpected invitation edit", tc.pattern)
		}
	}
}
