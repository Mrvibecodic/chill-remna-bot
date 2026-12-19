package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"remnabot/internal/model"
)

type maintHandlers struct {
	Handlers
	on     bool
	active int
}

type databaseMaintenanceProvider struct {
	adminTestProvider
	migrating bool
}

func (*databaseMaintenanceProvider) EnterWork() bool { return false }
func (*databaseMaintenanceProvider) LeaveWork()      {}
func (*databaseMaintenanceProvider) AdminCabinetAccess() (model.AdminCabinetConfig, int64) {
	return model.AdminCabinetConfig{}, 0
}
func (p *databaseMaintenanceProvider) AdminWebDatabaseProgressAccess() (model.AdminCabinetConfig, int64) {
	if p.migrating {
		return p.cfg, p.id
	}
	return model.AdminCabinetConfig{}, 0
}
func (*databaseMaintenanceProvider) AdminWebDatabaseStatus() model.AdminDatabaseStatus {
	return model.AdminDatabaseStatus{Kind: model.DBSQLite, Stage: "provisioning"}
}
func (*databaseMaintenanceProvider) AdminWebSwitchDatabase(string, string, string) error {
	panic("database writes must stay blocked during maintenance")
}

func TestWrap_DatabaseProgressRequiresAnExistingSessionDuringMigration(t *testing.T) {
	p := &databaseMaintenanceProvider{
		adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42},
		migrating:         true,
	}
	s := newServer(nil, p)
	login := httptest.NewRecorder()
	if err := s.newAdminSession(login, p.cfg, p.id, "password"); err != nil {
		t.Fatal(err)
	}
	handler := s.wrap(s.mux())
	call := func(method, path string, signedIn bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://example.test"+path, nil)
		if signedIn {
			r.AddCookie(login.Result().Cookies()[0])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := call(http.MethodGet, "/api/admin/database", true); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"stage":"provisioning"`) {
		t.Fatalf("migration progress: %d %s", w.Code, w.Body)
	}
	if code := call(http.MethodGet, "/api/admin/database", false).Code; code != http.StatusUnauthorized {
		t.Fatalf("progress without a session: %d", code)
	}
	if code := call(http.MethodPost, "/api/admin/database", true).Code; code != http.StatusServiceUnavailable {
		t.Fatalf("database mutation during migration: %d", code)
	}
	if code := call(http.MethodGet, "/api/admin/session", true).Code; code != http.StatusServiceUnavailable {
		t.Fatalf("general session endpoint during migration: %d", code)
	}
	p.migrating = false
	if code := call(http.MethodGet, "/api/admin/database", true).Code; code != http.StatusUnauthorized {
		t.Fatalf("progress during a backup restore: %d", code)
	}
}

func (m *maintHandlers) EnterWork() bool {
	if m.on {
		return false
	}
	m.active++
	return true
}
func (m *maintHandlers) LeaveWork() { m.active-- }

// Во время восстановления базы вебхуки и API отвечают 503, остальное живёт;
// начатые запросы отмечаются, чтобы восстановление их дождалось.
func TestWrap_Maintenance(t *testing.T) {
	mh := &maintHandlers{}
	s := newServer(nil, mh)
	inside := -1
	h := s.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inside = mh.active
		w.WriteHeader(http.StatusOK)
	}))
	call := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	paths := []struct{ method, path string }{
		{http.MethodPost, "/webhook/yookassa"},
		{http.MethodPost, "/webhook/remnawave"},
		{http.MethodGet, "/api/miniapp/me"},
		{http.MethodPost, "/api/cabinet/auth/login"},
	}
	for _, p := range paths {
		if got := call(p.method, p.path).Code; got != http.StatusOK {
			t.Fatalf("без техработ %s: %d", p.path, got)
		}
		if inside != 1 || mh.active != 0 {
			t.Fatalf("%s: запрос не отмечен (внутри %d, после %d)", p.path, inside, mh.active)
		}
	}
	mh.on = true
	for _, p := range paths {
		if got := call(p.method, p.path).Code; got != http.StatusServiceUnavailable {
			t.Fatalf("техработы %s: %d, ждали 503", p.path, got)
		}
	}
	if w := call(http.MethodGet, "/webhook/yoomoney/pay/x"); w.Code != http.StatusServiceUnavailable ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Fatalf("страница оплаты в техработы: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, p := range []string{"/healthz", "/miniapp/"} {
		if got := call(http.MethodGet, p).Code; got != http.StatusOK {
			t.Fatalf("техработы %s: %d, ждали 200", p, got)
		}
	}
}
