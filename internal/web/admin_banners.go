package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminBannersProvider interface {
	AdminWebBanners() []model.AdminWebBanner
	AdminWebBannerImage(context.Context, string) ([]byte, error)
	AdminWebBannerUpload(context.Context, string, []byte) error
	AdminWebBannerReset(context.Context, string) error
}

func (s *Server) adminBanners(w http.ResponseWriter, r *http.Request, mutate bool) (adminBannersProvider, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.getAdminSession(r) || (mutate && !s.adminRequestSafe(r)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	p, ok := s.handlers.(adminBannersProvider)
	if !ok {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return nil, false
	}
	return p, true
}

func (s *Server) handleAdminBanners(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminBanners(w, r, false)
	if ok {
		writeJSON(w, http.StatusOK, map[string]any{"items": p.AdminWebBanners()})
	}
}
func (s *Server) handleAdminBannerImage(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminBanners(w, r, false)
	if !ok {
		return
	}
	data, err := p.AdminWebBannerImage(r.Context(), r.PathValue("key"))
	if err != nil {
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	typ, valid := SniffImage(data)
	if !valid {
		http.Error(w, "invalid image", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	_, _ = w.Write(data)
}
func (s *Server) handleAdminBannerUpload(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminBanners(w, r, true)
	if !ok {
		return
	}
	data, err := readAllLimited(r, 5<<20)
	if err != nil || len(data) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if p.AdminWebBannerUpload(r.Context(), r.PathValue("key"), data) != nil {
		http.Error(w, "upload failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
func (s *Server) handleAdminBannerReset(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminBanners(w, r, true)
	if !ok {
		return
	}
	if p.AdminWebBannerReset(r.Context(), r.PathValue("key")) != nil {
		http.Error(w, "reset failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
