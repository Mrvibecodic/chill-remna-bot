package web

import (
	"context"
	"net/http"
	"strconv"

	"remnabot/internal/i18n"
	"remnabot/internal/model"
)

type adminGrantProvider interface {
	AdminWebGrantOptions(context.Context, int64) (model.AdminGrantOptions, error)
	AdminWebGrantPreview(context.Context, int64, string, string, int, int, string) (model.AdminGrantPreview, error)
	AdminWebGrantCommit(context.Context, int64, string, string) (model.AdminGrantResult, error)
}

func (s *Server) handleAdminGrantOptions(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminGrantProvider](s, w)
	if !ok {
		return
	}
	options, err := p.AdminWebGrantOptions(adminGrantContext(r), id)
	if err != nil {
		http.Error(w, "unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, options)
}

func (s *Server) adminGrantRequest(w http.ResponseWriter, r *http.Request) (adminGrantProvider, int64, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.adminRequestSafe(r) || !s.getAdminSession(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, 0, false
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return nil, 0, false
	}
	p, ok := s.handlers.(adminGrantProvider)
	if !ok {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return nil, 0, false
	}
	return p, id, true
}
func (s *Server) handleAdminGrantPreview(w http.ResponseWriter, r *http.Request) {
	p, id, ok := s.adminGrantRequest(w, r)
	if !ok {
		return
	}
	data, err := readAllLimited(r, 4096)
	var req struct {
		Code   string `json:"code"`
		Pack   string `json:"pack"`
		Months int    `json:"months"`
		Days   int    `json:"days"`
	}
	if err != nil || decodeAdminJSON(data, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	preview, err := p.AdminWebGrantPreview(adminGrantContext(r), id, req.Code, req.Pack, req.Months, req.Days, adminPlanIOOwner(r))
	if err != nil {
		http.Error(w, "preview unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}
func (s *Server) handleAdminGrantCommit(w http.ResponseWriter, r *http.Request) {
	p, id, ok := s.adminGrantRequest(w, r)
	if !ok {
		return
	}
	data, err := readAllLimited(r, 4096)
	var req struct {
		Nonce string `json:"nonce"`
	}
	if err != nil || decodeAdminJSON(data, &req) != nil || len(req.Nonce) != 32 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	result, err := p.AdminWebGrantCommit(adminGrantContext(r), id, req.Nonce, adminPlanIOOwner(r))
	if err != nil {
		http.Error(w, "grant failed; inspect subscription before retrying", http.StatusConflict)
		return
	}
	status := http.StatusOK
	if result.Partial {
		status = http.StatusMultiStatus
	}
	writeJSON(w, status, result)
}

func adminGrantContext(r *http.Request) context.Context {
	return i18n.WithLanguage(r.Context(), r.Header.Get("X-Admin-Language"))
}
