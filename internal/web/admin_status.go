package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminSystemStatusProvider interface {
	AdminWebSystemStatus(context.Context) model.AdminSystemStatus
}

func (s *Server) handleAdminSystemStatus(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminSystemStatusProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebSystemStatus(r.Context()))
}
