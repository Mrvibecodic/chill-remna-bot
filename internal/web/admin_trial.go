package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminTrialProvider interface {
	AdminWebTrial() model.TrialConfig
	AdminWebSetTrial(context.Context, model.TrialConfig) error
}

type adminTrialQuickProvider interface {
	AdminWebSetTrialQuick(context.Context, int, int, int) error
}

type adminTrialSquadsProvider interface {
	AdminWebSquads(context.Context) model.AdminWebSquads
	AdminWebSetTrialSquads(context.Context, []string, string) error
}

func (s *Server) handleAdminTrialSquads(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminTrialSquadsProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, 200, p.AdminWebSquads(r.Context()))
}

func (s *Server) handleAdminTrialSquadsSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 16384)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Internal *[]string `json:"internal"`
		External *string   `json:"external"`
	}
	if decodeAdminJSON(data, &q) != nil || q.Internal == nil || q.External == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTrialSquadsProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetTrialSquads(r.Context(), *q.Internal, *q.External) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

type adminTrialInput struct {
	Enabled        *bool   `json:"enabled"`
	Days           *int    `json:"days"`
	TrafficGB      *int    `json:"traffic_gb"`
	DeviceLimit    *int    `json:"device_limit"`
	Strategy       *string `json:"strategy"`
	AllowBuy       *bool   `json:"allow_buy"`
	Email          *bool   `json:"email"`
	AddSub         *bool   `json:"addsub"`
	ResetUnused    *bool   `json:"reset_unused"`
	ResetUnusedPct *int    `json:"reset_unused_pct"`
	ResetUnusedMax *int    `json:"reset_unused_max"`
}

func (s *Server) handleAdminTrial(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminTrialProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, 200, p.AdminWebTrial())
}

func (s *Server) handleAdminTrialSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 4096)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q adminTrialInput
	if decodeAdminJSON(data, &q) != nil || q.Enabled == nil || q.Days == nil || q.TrafficGB == nil || q.DeviceLimit == nil || q.Strategy == nil || q.AllowBuy == nil || q.Email == nil || q.AddSub == nil || q.ResetUnused == nil || q.ResetUnusedPct == nil || q.ResetUnusedMax == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTrialProvider](s, w)
	if !ok {
		return
	}
	t := model.TrialConfig{Enabled: *q.Enabled, Days: *q.Days, TrafficGB: *q.TrafficGB, DeviceLimit: *q.DeviceLimit, Strategy: *q.Strategy, AllowBuy: *q.AllowBuy, Email: *q.Email, AddSub: *q.AddSub, ResetUnused: *q.ResetUnused, ResetUnusedPct: *q.ResetUnusedPct, ResetUnusedMax: *q.ResetUnusedMax}
	if p.AdminWebSetTrial(r.Context(), t) != nil {
		http.Error(w, "invalid trial", http.StatusBadRequest)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleAdminTrialQuick(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 1024)
	var q struct {
		Days        *int `json:"days"`
		TrafficGB   *int `json:"traffic_gb"`
		DeviceLimit *int `json:"device_limit"`
	}
	if err != nil || decodeAdminJSON(data, &q) != nil || q.Days == nil || q.TrafficGB == nil || q.DeviceLimit == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTrialQuickProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebSetTrialQuick(r.Context(), *q.Days, *q.TrafficGB, *q.DeviceLimit); err != nil {
		http.Error(w, "quick trial settings not saved", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
