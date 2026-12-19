package web

import "net/http"

// Общий каркас обработчиков /api/admin. Ответы при отказе прежние:
// чтение без сессии — 401 «unauthorized», запись без сессии, CSRF или
// Origin — 403 «forbidden», нет провайдера — 503 «unavailable».

// adminRead запрещает кэширование и проверяет сессию для чтения.
func (s *Server) adminRead(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	if !s.getAdminSession(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return false
	}
	return true
}

// adminWrite запрещает кэширование и проверяет сессию, CSRF и Origin для записи.
func (s *Server) adminWrite(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Cache-Control", "no-store")
	if !s.adminRequestSafe(r) || !s.getAdminSession(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	return true
}

// adminProvider возвращает обработчики бота с нужными методами кабинета.
func adminProvider[T any](s *Server, w http.ResponseWriter) (T, bool) {
	p, ok := s.handlers.(T)
	if !ok {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}
	return p, ok
}

// adminAllowed — adminWrite для изменения, adminRead для чтения: для
// обработчиков, которые на одном маршруте и читают, и пишут.
func (s *Server) adminAllowed(w http.ResponseWriter, r *http.Request, mutate bool) bool {
	if mutate {
		return s.adminWrite(w, r)
	}
	return s.adminRead(w, r)
}

// adminAccess проверяет доступ и возвращает провайдер одним вызовом.
func adminAccess[T any](s *Server, w http.ResponseWriter, r *http.Request, mutate bool) (T, bool) {
	if !s.adminAllowed(w, r, mutate) {
		var zero T
		return zero, false
	}
	return adminProvider[T](s, w)
}
