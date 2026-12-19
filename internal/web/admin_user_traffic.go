package web

import (
	"context"
	"net/http"
	"strconv"
)

type adminUserTrafficProvider interface {
	AdminWebUserTrafficPreview(context.Context, int64) (string, string, error)
	AdminWebSetUserTraffic(context.Context, int64, string, int64, int64) error
}

func (s *Server) handleAdminUserTrafficPreview(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserTrafficProvider](s, w)
	if !ok {
		return
	}
	ref, limit, err := p.AdminWebUserTrafficPreview(r.Context(), uid)
	if err != nil {
		http.Error(w, "unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ref": ref, "limit_bytes": limit})
}

func (s *Server) handleAdminUserTraffic(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := readAllLimited(r, 2048)
	var q struct {
		Ref      string `json:"ref"`
		Expected string `json:"expected_bytes"`
		Next     string `json:"limit_bytes"`
		Confirm  bool   `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm || q.Ref == "" || len(q.Ref) > 256 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	expected, e1 := strconv.ParseInt(q.Expected, 10, 64)
	next, e2 := strconv.ParseInt(q.Next, 10, 64)
	if e1 != nil || e2 != nil || expected < 0 || next < 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserTrafficProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetUserTraffic(r.Context(), uid, q.Ref, expected, next) != nil {
		http.Error(w, "limit changed or update failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
