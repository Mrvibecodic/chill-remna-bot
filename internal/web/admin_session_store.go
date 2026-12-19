package web

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Сеансы админки живут в памяти и сбрасываются при перезапуске бота. Исключение
// — перезапуск ради обновления: иначе кабинет, из которого обновление запущено,
// после перезапуска показывал бы вход, и не было бы видно, чем оно кончилось.
// При остановке процесса, пока идёт обновление, сеансы (хеши кук, не сами куки)
// пишутся в файл, новый процесс читает его при запуске и сразу удаляет.

// adminSessionKeeper — бот сообщает, что текущая остановка — перезапуск для
// обновления.
type adminSessionKeeper interface{ AdminWebKeepSessions() bool }

// Сохранённые сеансы старше этого не поднимаются: перезапуск для обновления
// занимает минуты, а не часы.
const adminSessionFileMaxAge = 30 * time.Minute

type storedAdminSession struct {
	Hash    string `json:"h"`
	AdminID int64  `json:"id"`
	Version uint64 `json:"v"`
	Method  string `json:"m"`
	Expires int64  `json:"e"`
	CSRF    string `json:"c"`
}

// SetAdminSessionFile задаёт файл для передачи сеансов админки через
// перезапуск при обновлении. Вызывается до Run.
func (s *Server) SetAdminSessionFile(path string) { s.adminSessionFile = path }

// loadAdminSessions поднимает сеансы, сохранённые прежним процессом.
func (s *Server) loadAdminSessions() {
	path := s.adminSessionFile
	if path == "" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	data, err := os.ReadFile(path)
	if rerr := os.Remove(path); rerr != nil && s.log != nil {
		s.log.Warn("сеансы админки: файл не удалён", "err", rerr)
	}
	if err != nil || time.Since(info.ModTime()) > adminSessionFileMaxAge {
		return
	}
	var list []storedAdminSession
	if json.Unmarshal(data, &list) != nil {
		return
	}
	epoch := s.adminSessionEpoch()
	now := time.Now()
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	if s.adminSessions == nil {
		s.adminSessions = make(map[[32]byte]adminSession)
	}
	for _, e := range list {
		raw, err := hex.DecodeString(e.Hash)
		expires := time.Unix(e.Expires, 0)
		if err != nil || len(raw) != 32 || len(e.CSRF) != 43 || e.AdminID == 0 || !now.Before(expires) || len(s.adminSessions) >= 1024 {
			continue
		}
		var key [32]byte
		copy(key[:], raw)
		s.adminSessions[key] = adminSession{adminID: e.AdminID, version: e.Version, method: e.Method, expires: expires, restoreEpoch: epoch, csrf: e.CSRF}
	}
}

// saveAdminSessions пишет действующие сеансы в файл, если бот останавливается
// для обновления.
func (s *Server) saveAdminSessions() {
	path := s.adminSessionFile
	if path == "" {
		return
	}
	if k, ok := s.handlers.(adminSessionKeeper); !ok || !k.AdminWebKeepSessions() {
		return
	}
	epoch := s.adminSessionEpoch()
	now := time.Now()
	s.adminMu.Lock()
	list := make([]storedAdminSession, 0, len(s.adminSessions))
	for key, v := range s.adminSessions {
		if v.restoreEpoch != epoch || !now.Before(v.expires) {
			continue
		}
		list = append(list, storedAdminSession{Hash: hex.EncodeToString(key[:]), AdminID: v.adminID, Version: v.version, Method: v.method, Expires: v.expires.Unix(), CSRF: v.csrf})
	}
	s.adminMu.Unlock()
	if len(list) == 0 {
		return
	}
	data, err := json.Marshal(list)
	if err == nil {
		err = writeFileAtomic(path, data)
	}
	if err != nil && s.log != nil {
		s.log.Warn("сеансы админки не сохранены перед обновлением", "err", err)
	}
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".admin-sessions-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(name, 0o600)
	}
	if err == nil {
		err = os.Rename(name, path)
	}
	if err != nil {
		_ = os.Remove(name)
	}
	return err
}
