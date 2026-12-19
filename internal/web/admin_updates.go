package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminUpdatesProvider interface {
	AdminWebUpdates() (model.AdminWebUpdates, error)
	AdminWebSetUpdates(context.Context, bool, string) error
	AdminWebCheckUpdate(context.Context) (model.AdminWebUpdateCheck, error)
	AdminWebStartUpdate(context.Context) error
}

func (s *Server) handleAdminUpdateStart(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Confirm bool `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUpdatesProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebStartUpdate(r.Context()) != nil {
		http.Error(w, "update unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) handleAdminUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminUpdatesProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebCheckUpdate(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleAdminUpdates(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminUpdatesProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebUpdates()
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleAdminUpdatesSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Enabled *bool  `json:"enabled"`
		Channel string `json:"channel"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Enabled == nil || (q.Channel != "stable" && q.Channel != "dev") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUpdatesProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetUpdates(r.Context(), *q.Enabled, q.Channel) != nil {
		http.Error(w, "save failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
