package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminWhitelistProvider interface {
	AdminWebWhitelist(context.Context, int) ([]model.AdminWebUser, []string, int, error)
	AdminWebWhitelistAdd(context.Context, string) (int, error)
	AdminWebWhitelistClear(context.Context) (int64, error)
	AdminWebWhitelistRemoveID(context.Context, int64) error
}

func (s *Server) adminWhitelist(w http.ResponseWriter, r *http.Request, mutate bool) (adminWhitelistProvider, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.getAdminSession(r) || (mutate && !s.adminRequestSafe(r)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	p, ok := s.handlers.(adminWhitelistProvider)
	if !ok {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return nil, false
	}
	return p, true
}
func (s *Server) handleAdminWhitelist(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminWhitelist(w, r, false)
	if !ok {
		return
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	users, ids, total, err := p.AdminWebWhitelist(r.Context(), page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users, "ids": ids, "total": total, "page": page})
}
func (s *Server) handleAdminWhitelistAdd(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminWhitelist(w, r, true)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 12*1024)
	var q struct {
		IDs string `json:"ids"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	n, err := p.AdminWebWhitelistAdd(r.Context(), q.IDs)
	if errors.Is(err, model.ErrWhitelistPartial) {
		writeJSON(w, http.StatusMultiStatus, map[string]any{"count": n, "partial": true})
		return
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"count": n})
}
func (s *Server) handleAdminWhitelistClear(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminWhitelist(w, r, true)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Confirm bool `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	n, err := p.AdminWebWhitelistClear(r.Context())
	if errors.Is(err, model.ErrWhitelistPartial) {
		writeJSON(w, http.StatusMultiStatus, map[string]any{"count": n, "partial": true})
		return
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"count": n})
}
func (s *Server) handleAdminWhitelistRemove(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminWhitelist(w, r, true)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	err = p.AdminWebWhitelistRemoveID(r.Context(), id)
	if errors.Is(err, model.ErrWhitelistPartial) {
		writeJSON(w, http.StatusMultiStatus, map[string]bool{"partial": true})
		return
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
