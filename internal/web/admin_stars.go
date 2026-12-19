package web

import (
	"context"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminStarsProvider interface {
	AdminWebStars() bool
	AdminWebSetStars(context.Context, bool) error
}

type adminStarsRefundProvider interface {
	AdminWebStarsRefundOffers(context.Context) ([]model.AdminStarsRefundOffer, error)
	AdminWebRefundStars(context.Context, int64, string, int) error
}

func (s *Server) handleAdminStarsRefundOffers(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminStarsRefundProvider](s, w)
	if !ok {
		return
	}
	items, err := p.AdminWebStarsRefundOffers(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleAdminStarsRefund(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		UserID   string `json:"user_id"`
		ChargeID string `json:"charge_id"`
		Amount   int    `json:"amount"`
		Confirm  bool   `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm || q.Amount <= 0 || q.ChargeID == "" || len(q.ChargeID) > 256 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	uid, err := strconv.ParseInt(q.UserID, 10, 64)
	if err != nil || uid <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminStarsRefundProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebRefundStars(r.Context(), uid, q.ChargeID, q.Amount); err != nil {
		http.Error(w, "refund not confirmed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminStars(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminStarsProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": p.AdminWebStars()})
}

func (s *Server) handleAdminStarsSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Enabled *bool `json:"enabled"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Enabled == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminStarsProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetStars(r.Context(), *q.Enabled) != nil {
		http.Error(w, "save failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
