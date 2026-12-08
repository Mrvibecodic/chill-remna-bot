package web

import (
	"context"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminUserSquadsProvider interface {
	AdminWebUserSquads(context.Context, int64) (model.AdminUserSquads, error)
	AdminWebSetUserSquads(context.Context, int64, string, []string, []string) error
}

type adminUserExternalSquadProvider interface {
	AdminWebSetUserExternalSquad(context.Context, int64, string, string, string) error
}

func (s *Server) handleAdminUserExternalSquad(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserExternalSquadProvider](s, w)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4096)
	var update struct {
		Ref      string  `json:"ref"`
		Expected *string `json:"expected"`
		Squad    *string `json:"squad"`
		Confirm  bool    `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &update) != nil || !update.Confirm || update.Ref == "" || update.Expected == nil || update.Squad == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := p.AdminWebSetUserExternalSquad(r.Context(), uid, update.Ref, *update.Expected, *update.Squad); err != nil {
		http.Error(w, "external squad change not confirmed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminUserSquads(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	if !s.getAdminSession(r) || (!read && (r.Method != http.MethodPost || !s.adminRequestSafe(r))) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserSquadsProvider](s, w)
	if !ok {
		return
	}
	if read {
		result, err := p.AdminWebUserSquads(r.Context(), uid)
		if err != nil {
			http.Error(w, "unavailable", http.StatusConflict)
			return
		}
		writeJSON(w, 200, result)
		return
	}
	body, err := readAllLimited(r, 128<<10)
	var q struct {
		Ref      string    `json:"ref"`
		Expected *[]string `json:"expected"`
		Selected *[]string `json:"selected"`
		Confirm  bool      `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm || q.Ref == "" || q.Expected == nil || q.Selected == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err = p.AdminWebSetUserSquads(r.Context(), uid, q.Ref, *q.Expected, *q.Selected); err != nil {
		http.Error(w, "squads changed or update failed", http.StatusConflict)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
