package web

import (
	"context"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminUserExpiryProvider interface {
	AdminWebUserExpiry(context.Context, int64) (model.AdminUserExpiryPreview, error)
	AdminWebShortenUserExpiry(context.Context, int64, string, string, string) (model.AdminUserExpiryResult, error)
}

func (s *Server) handleAdminUserExpiry(w http.ResponseWriter, r *http.Request) {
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
	p, ok := adminProvider[adminUserExpiryProvider](s, w)
	if !ok {
		return
	}
	if read {
		preview, err := p.AdminWebUserExpiry(r.Context(), uid)
		if err != nil {
			http.Error(w, "subscription unavailable", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, preview)
		return
	}
	body, err := readAllLimited(r, 2048)
	var q struct {
		Ref      string `json:"ref"`
		Expected string `json:"expected"`
		Expiry   string `json:"expiry"`
		Confirm  bool   `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm || q.Ref == "" || q.Expected == "" || q.Expiry == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	result, err := p.AdminWebShortenUserExpiry(r.Context(), uid, q.Ref, q.Expected, q.Expiry)
	if err != nil {
		http.Error(w, "expiry changed or update failed", http.StatusConflict)
		return
	}
	status := http.StatusOK
	if !result.LocalSynced || !result.AddSubSynced {
		status = http.StatusMultiStatus
	}
	writeJSON(w, status, result)
}
