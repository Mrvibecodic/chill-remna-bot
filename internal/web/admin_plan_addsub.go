package web

import (
	"context"
	"net/http"
)

type adminPlanAddSubProvider interface {
	AdminWebSetPlanAddSub(context.Context, string, string, *int, []string) error
}

func (s *Server) handleAdminPlanAddSubSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 16384)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Mode    *string   `json:"mode"`
		Traffic *int      `json:"traffic"`
		Squads  *[]string `json:"squads"`
	}
	if decodeAdminJSON(data, &q) != nil || q.Mode == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanAddSubProvider](s, w)
	if !ok {
		return
	}
	var squads []string
	if q.Squads != nil {
		squads = *q.Squads
		if squads == nil {
			squads = []string{}
		}
	}
	if p.AdminWebSetPlanAddSub(r.Context(), r.PathValue("code"), *q.Mode, q.Traffic, squads) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
