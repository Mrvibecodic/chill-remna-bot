package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminLegalProvider interface {
	AdminWebLegal() model.LegalConfig
	AdminWebSetLegal(context.Context, model.LegalConfig) error
	AdminWebResetLegalConsent(context.Context) error
}

func (s *Server) handleAdminLegal(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminLegalProvider](s, w)
	if !ok {
		return
	}
	c := p.AdminWebLegal()
	writeJSON(w, http.StatusOK, map[string]any{"terms": c.Terms, "privacy": c.Privacy, "in_menu": c.InMenu, "gate_buy": c.GateBuy, "gate_start": c.GateStart, "on_pay": c.OnPay})
}

func (s *Server) handleAdminLegalSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 210000)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Terms     *model.LegalDoc `json:"terms"`
		Privacy   *model.LegalDoc `json:"privacy"`
		InMenu    *bool           `json:"in_menu"`
		GateBuy   *bool           `json:"gate_buy"`
		GateStart *bool           `json:"gate_start"`
		OnPay     *bool           `json:"on_pay"`
	}
	if decodeAdminJSON(data, &q) != nil || q.Terms == nil || q.Privacy == nil || q.InMenu == nil || q.GateBuy == nil || q.GateStart == nil || q.OnPay == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminLegalProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebSetLegal(r.Context(), model.LegalConfig{Terms: *q.Terms, Privacy: *q.Privacy, InMenu: *q.InMenu, GateBuy: *q.GateBuy, GateStart: *q.GateStart, OnPay: *q.OnPay}); err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminLegalReset(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 128)
	if err != nil || string(data) != `{"confirm":true}` {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminLegalProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebResetLegalConsent(r.Context()); err != nil {
		http.Error(w, "failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
