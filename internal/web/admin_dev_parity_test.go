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

// devParityProvider — заглушка разделов, перенесённых из бота после базы ЛК:
// свои кнопки меню, отключение промокодов, реф-доступ, перевыпуск ссылки.
type devParityProvider struct {
	adminTestProvider
	menuErr error
	got     model.AdminMenuButtonChange
	refOn   bool
	regen   string
	promo   string
}

func (*devParityProvider) AdminWebMenuButtons() model.AdminMenuButtons {
	return model.AdminMenuButtons{Items: []model.MenuButton{{ID: "a1", Text: "Канал"}}, Max: 12, TextMax: 40}
}
func (*devParityProvider) AdminWebSetMenuButtonsTop(context.Context, bool) error { return nil }
func (p *devParityProvider) AdminWebAddMenuButton(context.Context, string, string, string) (string, error) {
	return "b2", p.menuErr
}
func (p *devParityProvider) AdminWebEditMenuButton(_ context.Context, _ string, ch model.AdminMenuButtonChange) error {
	p.got = ch
	return p.menuErr
}
func (p *devParityProvider) AdminWebMoveMenuButton(context.Context, string, int) error {
	return p.menuErr
}
func (p *devParityProvider) AdminWebDeleteMenuButton(context.Context, string) error { return p.menuErr }
func (p *devParityProvider) AdminWebSetMenuButtonIcon(context.Context, string, string) error {
	return p.menuErr
}
func (p *devParityProvider) AdminWebRefAccess() (bool, bool) { return p.refOn, false }
func (p *devParityProvider) AdminWebSetRefAccess(_ context.Context, on bool) error {
	p.refOn = on
	return nil
}
func (p *devParityProvider) AdminWebRegenPlanLink(_ context.Context, code string) error {
	p.regen = code
	return nil
}
func (p *devParityProvider) AdminWebSetPromoDisabled(_ context.Context, code string, _ bool) error {
	if code != "GIFT" {
		return model.ErrPromoNotFound
	}
	p.promo = code
	return nil
}
func (*devParityProvider) AdminWebPromoUses(_ context.Context, code string, page int) (*model.AdminPromoUses, error) {
	return &model.AdminPromoUses{Code: code, Page: page, Total: 1, Items: []model.AdminPromoUse{{TelegramID: 5}}}, nil
}

func TestAdminDevParityRoutes(t *testing.T) {
	p := &devParityProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}}
	s := newServer(nil, p)
	session := httptest.NewRecorder()
	if err := s.newAdminSession(session, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	cookie := session.Result().Cookies()[0]
	do := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		var r *http.Request
		if method == http.MethodGet {
			r = httptest.NewRequest(method, "https://example.test"+path, nil)
			r.AddCookie(cookie)
		} else {
			r = httptest.NewRequest(method, "https://example.test"+path, strings.NewReader(body))
			r.Header.Set("Origin", "https://example.test")
			r.Header.Set("X-Admin-Request", "1")
			r.AddCookie(cookie)
			setAdminTestCSRF(s, r)
		}
		w := httptest.NewRecorder()
		s.mux().ServeHTTP(w, r)
		return w
	}

	if w := do(http.MethodGet, "/api/admin/menu-buttons", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"a1"`) {
		t.Fatalf("список кнопок: %d %s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPost, "/api/admin/menu-buttons", `{"action":"edit","id":"a1","change":{"hidden":true}}`); w.Code != 200 || p.got.Hidden == nil || !*p.got.Hidden || p.got.Text != nil {
		t.Fatalf("правка: %d %+v", w.Code, p.got)
	}
	if w := do(http.MethodPost, "/api/admin/menu-buttons", `{"action":"edit","id":"a1"}`); w.Code != 400 {
		t.Fatalf("правка без полей: %d", w.Code)
	}
	for _, tc := range []struct {
		err  error
		code int
		key  string
	}{
		{model.AdminMenuButtonError{Code: "bad_url"}, 400, "bad_url"},
		{model.ErrMenuButtonGone, 404, "gone"},
		{model.ErrMenuButtonsFull, 409, "full"},
	} {
		p.menuErr = tc.err
		w := do(http.MethodPost, "/api/admin/menu-buttons", `{"action":"add","kind":"url","text":"x","url":"y"}`)
		var body struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		if w.Code != tc.code || body.Error != tc.key {
			t.Errorf("%v: %d %s", tc.err, w.Code, w.Body.String())
		}
	}

	if w := do(http.MethodPost, "/api/admin/access-mode/ref", `{"enabled":true}`); w.Code != 200 || !p.refOn {
		t.Fatalf("реф-доступ: %d", w.Code)
	}
	if w := do(http.MethodPost, "/api/admin/access-mode/ref", `{}`); w.Code != 400 {
		t.Fatalf("реф-доступ без значения: %d", w.Code)
	}
	if w := do(http.MethodPost, "/api/admin/plans/vip/access/link", `{"confirm":false}`); w.Code != 400 || p.regen != "" {
		t.Fatalf("перевыпуск без подтверждения: %d", w.Code)
	}
	if w := do(http.MethodPost, "/api/admin/plans/vip/access/link", `{"confirm":true}`); w.Code != 200 || p.regen != "vip" {
		t.Fatalf("перевыпуск: %d %q", w.Code, p.regen)
	}
	if w := do(http.MethodPost, "/api/admin/promos/disabled", `{"value":"GONE","disabled":true}`); w.Code != 404 {
		t.Fatalf("отключение несуществующего кода: %d", w.Code)
	}
	if w := do(http.MethodPost, "/api/admin/promos/disabled", `{"value":"GIFT","disabled":true}`); w.Code != 200 || p.promo != "GIFT" {
		t.Fatalf("отключение кода: %d", w.Code)
	}
	if w := do(http.MethodGet, "/api/admin/promos/uses?code=GIFT&page=2", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"page":2`) {
		t.Fatalf("история кода: %d %s", w.Code, w.Body.String())
	}
}
