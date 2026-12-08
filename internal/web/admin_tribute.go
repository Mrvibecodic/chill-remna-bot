package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminTributeProvider interface {
	AdminWebTributeLinks() []model.AdminWebTributeLink
	AdminWebTributeChange(context.Context, string, string, string) error
	AdminWebTributeSubscriptions(context.Context) ([]model.AdminWebTributeSubscription, error)
}

func (s *Server) handleAdminTributeSubscriptions(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminTributeProvider](s, w)
	if !ok {
		return
	}
	items, err := p.AdminWebTributeSubscriptions(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleAdminTributeLinks(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminTributeProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": p.AdminWebTributeLinks()})
}

func (s *Server) handleAdminTributeChange(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 8192)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Action  string `json:"action"`
		Plan    string `json:"plan"`
		Value   string `json:"value"`
		Confirm bool   `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || !q.Confirm || len(q.Plan) > 128 || len(q.Value) > 2048 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTributeProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebTributeChange(r.Context(), q.Action, q.Plan, q.Value) != nil {
		http.Error(w, "change failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
