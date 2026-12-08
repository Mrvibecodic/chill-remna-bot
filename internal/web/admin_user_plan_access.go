package web

import (
	"context"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminUserPlanAccessProvider interface {
	AdminWebUserPlanAccess(context.Context, int64) ([]model.AdminUserPlanAccess, error)
	AdminWebSetUserPlanAccess(context.Context, int64, string, bool) error
}

func (s *Server) handleAdminUserPlanAccess(w http.ResponseWriter, r *http.Request) {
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
	p, ok := adminProvider[adminUserPlanAccessProvider](s, w)
	if !ok {
		return
	}
	if read {
		items, err := p.AdminWebUserPlanAccess(r.Context(), uid)
		if err != nil {
			http.Error(w, "unavailable", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Code    string `json:"code"`
		Enabled *bool  `json:"enabled"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || q.Enabled == nil || !model.ValidPlanCode(q.Code) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := p.AdminWebSetUserPlanAccess(r.Context(), uid, q.Code, *q.Enabled); err != nil {
		http.Error(w, "operation may be partial", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
