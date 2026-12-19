package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminClientPreviewProvider interface {
	AdminWebClientPreview(context.Context) (model.AdminClientPreview, error)
	AdminWebClientPreviewPlans(context.Context) (model.AdminClientPreviewPlans, error)
	AdminWebClientPreviewImage(context.Context) ([]byte, error)
}

func (s *Server) handleAdminClientPreview(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	query := r.URL.Query()
	view := query.Get("view")
	if len(query) > 0 && (len(query) != 1 || len(query["view"]) != 1 || (view != "" && view != "plans")) {
		http.Error(w, "invalid preview view", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminClientPreviewProvider](s, w)
	if !ok {
		return
	}
	if view == "plans" {
		plans, err := p.AdminWebClientPreviewPlans(r.Context())
		if err != nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, http.StatusOK, plans)
		return
	}
	preview, err := p.AdminWebClientPreview(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleAdminClientPreviewImage(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := s.handlers.(adminClientPreviewProvider)
	if !ok {
		http.NotFound(w, r)
		return
	}
	data, err := p.AdminWebClientPreviewImage(r.Context())
	typ, valid := SniffImage(data)
	if err != nil || !valid {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
