package web

import (
	"context"
	"net/http"
)

type adminPlanSquadsProvider interface {
	AdminWebSetPlanSquads(context.Context, string, int, []string, string) error
}

func (s *Server) handleAdminPlanSquadsSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 16384)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Months   *int      `json:"months"`
		Internal *[]string `json:"internal"`
		External *string   `json:"external"`
	}
	if decodeAdminJSON(data, &q) != nil || q.Months == nil || q.Internal == nil || q.External == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanSquadsProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetPlanSquads(r.Context(), r.PathValue("code"), *q.Months, *q.Internal, *q.External) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
