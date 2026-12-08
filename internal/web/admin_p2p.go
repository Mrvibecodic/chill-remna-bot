package web

import (
	"context"
	"errors"
	"net/http"
	"remnabot/internal/model"
	"strconv"
	"strings"
)

type adminP2PProvider interface {
	AdminWebP2PPending(context.Context) ([]model.AdminWebP2PRequest, error)
	AdminWebP2PApprove(context.Context, int64, string) error
	AdminWebP2PReject(context.Context, int64, string) error
	AdminWebP2PReceipt(context.Context, int64) ([]byte, error)
}

type adminP2PAmountProvider interface {
	AdminWebP2PAmount(context.Context, int64, string) error
}

func (s *Server) handleAdminP2PAmount(w http.ResponseWriter, r *http.Request) {
	_, ok := s.adminP2P(w, r, true)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Amount string `json:"amount"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminP2PAmountProvider](s, w)
	if !ok {
		return
	}
	if err = p.AdminWebP2PAmount(r.Context(), id, q.Amount); err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) adminP2P(w http.ResponseWriter, r *http.Request, mutate bool) (adminP2PProvider, bool) {
	w.Header().Set("Cache-Control", "no-store")
	if !s.getAdminSession(r) || (mutate && !s.adminRequestSafe(r)) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return nil, false
	}
	p, ok := s.handlers.(adminP2PProvider)
	if !ok {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return nil, false
	}
	return p, true
}
func (s *Server) handleAdminP2PList(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminP2P(w, r, false)
	if !ok {
		return
	}
	items, err := p.AdminWebP2PPending(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
func (s *Server) handleAdminP2PReceipt(w http.ResponseWriter, r *http.Request) {
	p, ok := s.adminP2P(w, r, false)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	data, err := p.AdminWebP2PReceipt(r.Context(), id)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	typ := http.DetectContentType(data)
	if !strings.HasPrefix(typ, "image/jpeg") && !strings.HasPrefix(typ, "image/png") && !strings.HasPrefix(typ, "image/webp") && !strings.HasPrefix(typ, "application/pdf") {
		http.Error(w, "unsupported receipt", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Content-Disposition", "attachment; filename=receipt")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}
func (s *Server) adminP2PDecision(w http.ResponseWriter, r *http.Request, approve bool) {
	p, ok := s.adminP2P(w, r, true)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	body, err := readAllLimited(r, 8192)
	var q struct {
		Confirm bool   `json:"confirm"`
		Reason  string `json:"reason"`
		// Price — сумма с карточки, которую подтвердил администратор.
		Price string `json:"price"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm || (approve && q.Price == "") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if approve {
		err = p.AdminWebP2PApprove(r.Context(), id, q.Price)
	} else {
		err = p.AdminWebP2PReject(r.Context(), id, q.Reason)
	}
	if errors.Is(err, model.ErrP2PDecisionPartial) {
		writeJSON(w, http.StatusMultiStatus, map[string]bool{"partial": true})
		return
	}
	if err != nil {
		http.Error(w, "decision failed; check request and subscription before retrying", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
func (s *Server) handleAdminP2PApprove(w http.ResponseWriter, r *http.Request) {
	s.adminP2PDecision(w, r, true)
}
func (s *Server) handleAdminP2PReject(w http.ResponseWriter, r *http.Request) {
	s.adminP2PDecision(w, r, false)
}
