package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminMiniAppProvider interface {
	AdminWebMiniApp() (model.AdminWebMiniApp, error)
	AdminWebSetMiniApp(context.Context, bool) error
}

func (s *Server) handleAdminMiniApp(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminMiniAppProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebMiniApp()
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleAdminMiniAppSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Enabled *bool `json:"enabled"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Enabled == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminMiniAppProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetMiniApp(r.Context(), *q.Enabled) != nil {
		http.Error(w, "save failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
