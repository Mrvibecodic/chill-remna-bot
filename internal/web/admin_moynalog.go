package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminMoyNalogProvider interface {
	AdminWebMoyNalog() model.AdminWebMoyNalog
	AdminWebSetMoyNalog(context.Context, bool, string, string, *string) error
}

func (s *Server) handleAdminMoyNalog(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminMoyNalogProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebMoyNalog())
}

func (s *Server) handleAdminMoyNalogSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 8192)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Enabled     *bool   `json:"enabled"`
		Login       *string `json:"login"`
		ServiceName *string `json:"service_name"`
		Password    *string `json:"password"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Enabled == nil || q.Login == nil || q.ServiceName == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminMoyNalogProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetMoyNalog(r.Context(), *q.Enabled, *q.Login, *q.ServiceName, q.Password) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
