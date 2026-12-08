package web

import (
	"context"
	"net/http"
	"strconv"
)

type adminUserDeviceLimitProvider interface {
	AdminWebUserDeviceLimitPreview(context.Context, int64) (string, string, error)
	AdminWebSetUserDeviceLimit(context.Context, int64, string, string, string) error
}

func (s *Server) handleAdminUserDeviceLimit(w http.ResponseWriter, r *http.Request) {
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
	p, ok := adminProvider[adminUserDeviceLimitProvider](s, w)
	if !ok {
		return
	}
	if read {
		ref, limit, err := p.AdminWebUserDeviceLimitPreview(r.Context(), uid)
		if err != nil {
			http.Error(w, "unavailable", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ref": ref, "limit": limit})
		return
	}
	body, err := readAllLimited(r, 2048)
	var q struct {
		Ref      string `json:"ref"`
		Expected string `json:"expected"`
		Limit    string `json:"limit"`
		Confirm  bool   `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm || q.Ref == "" || len(q.Ref) > 256 || q.Expected == "" || q.Limit == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := p.AdminWebSetUserDeviceLimit(r.Context(), uid, q.Ref, q.Expected, q.Limit); err != nil {
		http.Error(w, "limit changed or update failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
