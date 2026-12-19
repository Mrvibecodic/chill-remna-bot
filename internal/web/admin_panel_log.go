package web

import "net/http"

type adminPanelLogProvider interface {
	AdminWebAPILog() ([]map[string]any, bool)
	AdminWebClearAPILog() bool
}

func (s *Server) handleAdminPanelLog(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPanelLogProvider](s, w)
	if !ok {
		return
	}
	items, available := p.AdminWebAPILog()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "available": available})
}

func (s *Server) handleAdminPanelLogClear(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	p, ok := s.handlers.(adminPanelLogProvider)
	if !ok || !p.AdminWebClearAPILog() {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
