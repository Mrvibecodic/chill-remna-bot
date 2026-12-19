package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"remnabot/internal/model"
)

type keepSessionsTestProvider struct {
	epochTestProvider
	keep bool
}

func (p *keepSessionsTestProvider) AdminWebKeepSessions() bool { return p.keep }

func TestAdminSessionsSurviveUpdateRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "admin-sessions.json")
	p := &keepSessionsTestProvider{epochTestProvider: epochTestProvider{adminTestProvider: adminTestProvider{cfg: model.AdminCabinetConfig{Enabled: true}, id: 42}, epoch: 3}}
	newSession := func(s *Server) *http.Request {
		w := httptest.NewRecorder()
		if err := s.newAdminSession(w, p.cfg, p.id, "password"); err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodGet, "https://example.test/api/admin/session", nil)
		r.AddCookie(w.Result().Cookies()[0])
		return r
	}

	// Обычная остановка: сеансы не сохраняются.
	old := newServer(nil, p)
	old.SetAdminSessionFile(path)
	newSession(old)
	old.saveAdminSessions()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("sessions saved on a plain restart: %v", err)
	}

	// Остановка для обновления: сеанс переходит в новый процесс, где эпоха
	// восстановления начинается заново.
	p.keep = true
	r := newSession(old)
	want, ok := old.adminSessionForRequest(r)
	if !ok {
		t.Fatal("new session invalid")
	}
	old.saveAdminSessions()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("session file: %v %v", info, err)
	}
	p.keep, p.epoch = false, 0
	fresh := newServer(nil, p)
	fresh.SetAdminSessionFile(path)
	fresh.loadAdminSessions()
	got, ok := fresh.adminSessionForRequest(r)
	if !ok || got.csrf != want.csrf || got.csrf == "" {
		t.Fatal("session lost across update restart")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("session file left after load")
	}

	// Смена пароля после перезапуска по-прежнему завершает сеанс.
	p.cfg.SessionVersion++
	if fresh.getAdminSession(r) {
		t.Fatal("session survived session version change")
	}
	p.cfg.SessionVersion--

	// Старый файл не поднимается.
	p.keep, p.epoch = true, 0
	fresh.saveAdminSessions()
	stale := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, stale, stale); err != nil {
		t.Fatal(err)
	}
	third := newServer(nil, p)
	third.SetAdminSessionFile(path)
	third.loadAdminSessions()
	if third.getAdminSession(r) {
		t.Fatal("stale session file accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("stale session file left")
	}
}
