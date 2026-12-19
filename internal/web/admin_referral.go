package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminReferralTopProvider interface {
	AdminWebReferralTop(context.Context, string) ([]model.AdminWebReferralTopRow, error)
}

func (s *Server) handleAdminReferralTop(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	order := r.URL.Query().Get("order")
	switch order {
	case model.ReferralTopInvited, model.ReferralTopPaid, model.ReferralTopEarned:
	default:
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminReferralTopProvider](s, w)
	if !ok {
		return
	}
	items, err := p.AdminWebReferralTop(r.Context(), order)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

type adminReferralProvider interface {
	AdminWebReferral() model.ReferralConfig
	AdminWebSetReferral(context.Context, model.ReferralConfig) error
}

func (s *Server) handleAdminReferral(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminReferralProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebReferral())
}
func (s *Server) handleAdminReferralSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 4096)
	var req struct {
		Enabled      *bool   `json:"enabled"`
		BonusKind    *string `json:"bonus_kind"`
		BonusValue   *int    `json:"bonus_value"`
		OnFirstPay   *bool   `json:"on_first_pay"`
		InviteeKind  *string `json:"invitee_kind"`
		InviteeValue *int    `json:"invitee_value"`
		Percent      *int    `json:"percent"`
	}
	if err != nil || decodeAdminJSON(data, &req) != nil || req.Enabled == nil || req.BonusKind == nil || req.BonusValue == nil || req.OnFirstPay == nil || req.InviteeKind == nil || req.InviteeValue == nil || req.Percent == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminReferralProvider](s, w)
	if !ok {
		return
	}
	c := model.ReferralConfig{Enabled: *req.Enabled, BonusKind: *req.BonusKind, BonusValue: *req.BonusValue, OnFirstPay: *req.OnFirstPay, InviteeKind: *req.InviteeKind, InviteeValue: *req.InviteeValue, Percent: *req.Percent}
	if err := p.AdminWebSetReferral(r.Context(), c); err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
