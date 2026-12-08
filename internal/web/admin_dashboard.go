package web

import (
	"context"
	"net/http"
	"remnabot/internal/model"
)

type adminDashboardProvider interface {
	AdminWebDashboard(context.Context) (model.AdminWebDashboard, error)
}

func (s *Server) handleAdminDashboard(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminDashboardProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebDashboard(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, 200, d)
}
