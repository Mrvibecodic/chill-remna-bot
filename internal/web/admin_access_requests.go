package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminAccessRequestsProvider interface {
	AdminWebAccessRequests(context.Context, string, int) ([]model.AdminAccessRequest, int, error)
}

type adminAccessDecisionProvider interface {
	AdminWebDecideAccessRequest(context.Context, string, int64, string, bool) error
}

func (s *Server) handleAdminAccessRequests(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	query := r.URL.Query()
	kind := query.Get("kind")
	page := 0
	var err error
	if value := query.Get("page"); value != "" {
		page, err = strconv.Atoi(value)
	}
	if err != nil || page < 0 || page > 100000 || (kind != model.AdminAccessRequestP2P && kind != model.AdminAccessRequestCabinet) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminAccessRequestsProvider](s, w)
	if !ok {
		return
	}
	items, total, err := p.AdminWebAccessRequests(r.Context(), kind, page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}

// handleAdminAccessDecision решает заявку из очереди. Карточка присылает время
// заявки, которую показывала; если заявку уже решили или подали заново,
// ответ 409 decided, и решение не записывается.
func (s *Server) handleAdminAccessDecision(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		Kind        string `json:"kind"`
		UserID      string `json:"user_id"`
		RequestedAt string `json:"requested_at"`
		Approve     *bool  `json:"approve"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil || req.Approve == nil || req.RequestedAt == "" || len(req.RequestedAt) > 64 ||
		(req.Kind != model.AdminAccessRequestP2P && req.Kind != model.AdminAccessRequestCabinet) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	uid, err := strconv.ParseInt(req.UserID, 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminAccessDecisionProvider](s, w)
	if !ok {
		return
	}
	err = p.AdminWebDecideAccessRequest(r.Context(), req.Kind, uid, req.RequestedAt, *req.Approve)
	if errors.Is(err, model.ErrAccessRequestDecided) {
		writeJSON(w, http.StatusConflict, map[string]bool{"decided": true})
		return
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
