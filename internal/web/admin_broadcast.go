package web

import (
	"context"
	"net/http"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type adminBroadcastProvider interface {
	AdminWebBroadcastPreview(context.Context, string, []string, string) (model.AdminBroadcastPreview, error)
	AdminWebBroadcastStart(context.Context, string, string) error
	AdminWebBroadcastStop() error
	AdminWebBroadcastStatus() model.AdminBroadcastStatus
}

func (s *Server) adminBroadcastProvider(w http.ResponseWriter, r *http.Request, mutate bool) (adminBroadcastProvider, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.getAdminSession(r) || (mutate && !s.adminRequestSafe(r)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	p, ok := s.handlers.(adminBroadcastProvider)
	if !ok {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return nil, false
	}
	return p, true
}
func (s *Server) handleAdminBroadcastStatus(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminBroadcastProvider(w, r, false)
	if ok {
		writeJSON(w, http.StatusOK, p.AdminWebBroadcastStatus())
	}
}
func (s *Server) handleAdminBroadcastPreview(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminBroadcastProvider(w, r, true)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 16*1024)
	var req struct {
		Text     string   `json:"text"`
		Segments []string `json:"segments"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	ctx := i18n.WithLanguage(r.Context(), r.Header.Get("X-Admin-Language"))
	out, err := p.AdminWebBroadcastPreview(ctx, req.Text, req.Segments, adminPlanIOOwner(r))
	if err != nil {
		http.Error(w, "preview failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
func (s *Server) handleAdminBroadcastStart(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminBroadcastProvider(w, r, true)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		Nonce string `json:"nonce"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil || len(req.Nonce) != 32 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := p.AdminWebBroadcastStart(r.Context(), req.Nonce, adminPlanIOOwner(r)); err != nil {
		http.Error(w, "cannot start", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}
func (s *Server) handleAdminBroadcastStop(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminBroadcastProvider(w, r, true)
	if !ok {
		return
	}
	if err := p.AdminWebBroadcastStop(); err != nil {
		http.Error(w, "not running", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
