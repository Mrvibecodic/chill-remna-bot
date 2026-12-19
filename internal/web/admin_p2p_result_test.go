package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type p2pResultTestProvider struct {
	adminTestProvider
}

func (*p2pResultTestProvider) AdminWebP2PPending(context.Context) ([]model.AdminWebP2PRequest, error) {
	return nil, nil
}

func (*p2pResultTestProvider) AdminWebP2PApprove(context.Context, int64, string) error {
	return model.ErrP2PDecisionPartial
}

func (*p2pResultTestProvider) AdminWebP2PReject(context.Context, int64, string) error {
	return model.ErrP2PDecisionPartial
}

func (*p2pResultTestProvider) AdminWebP2PReceipt(context.Context, int64) ([]byte, error) {
	return nil, nil
}

func TestAdminP2PDecisionReturnsPartialResult(t *testing.T) {
	p := &p2pResultTestProvider{adminTestProvider: adminTestProvider{
		cfg: model.AdminCabinetConfig{Enabled: true}, id: 42,
	}}
	s := newServer(nil, p)
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := session.Result().Cookies()[0]
	for _, action := range []string{"approve", "reject"} {
		r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/p2p/210/"+action,
			strings.NewReader(`{"confirm":true,"reason":"fixture","price":"150"}`))
		r.Header.Set("Origin", "https://example.test")
		r.Header.Set("X-Admin-Request", "1")
		r.AddCookie(cookie)
		setAdminTestCSRF(s, r)
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		if w.Code != http.StatusMultiStatus || !strings.Contains(w.Body.String(), `"partial":true`) {
			t.Errorf("%s: %d %s", action, w.Code, w.Body.String())
		}
	}
}

// Без суммы с карточки одобрение не принимается: зачислить можно только то,
// что администратор видел.
func TestAdminP2PApproveRequiresShownPrice(t *testing.T) {
	p := &p2pResultTestProvider{adminTestProvider: adminTestProvider{
		cfg: model.AdminCabinetConfig{Enabled: true}, id: 42,
	}}
	s := newServer(nil, p)
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "https://example.test/api/admin/p2p/210/approve",
		strings.NewReader(`{"confirm":true}`))
	r.Header.Set("Origin", "https://example.test")
	r.Header.Set("X-Admin-Request", "1")
	r.AddCookie(session.Result().Cookies()[0])
	setAdminTestCSRF(s, r)
	w := httptest.NewRecorder()
	s.mux().ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("approve without price: %d %s", w.Code, w.Body.String())
	}
}
