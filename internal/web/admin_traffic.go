package web

import (
	"context"
	"net/http"
)

type adminTrafficProvider interface {
	AdminWebTrafficEdit(context.Context, string, string, string, string) error
}

func (s *Server) handleAdminTrafficEdit(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 4096)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Action  string `json:"action"`
		ID      string `json:"id"`
		Value   string `json:"value"`
		Confirm bool   `json:"confirm"`
	}
	if decodeAdminJSON(data, &q) != nil || (q.Action == "pack_delete" && !q.Confirm) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTrafficProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebTrafficEdit(r.Context(), r.PathValue("code"), q.Action, q.ID, q.Value) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
