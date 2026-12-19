package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminGraceProvider interface {
	AdminWebGrace(context.Context) model.AdminWebGrace
	AdminWebSetGrace(context.Context, model.GraceConfig) error
}

func (s *Server) handleAdminGrace(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminGraceProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebGrace(r.Context()))
}

func (s *Server) handleAdminGraceSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 4096)
	var q struct {
		Enabled          *bool   `json:"enabled"`
		Days             *int    `json:"days"`
		TrafficGB        *int    `json:"traffic_gb"`
		Strategy         *string `json:"strategy"`
		DeviceLimit      *int    `json:"device_limit"`
		InternalSquad    *string `json:"internal_squad"`
		ExternalSquad    *string `json:"external_squad"`
		ResetTrafficExit *bool   `json:"reset_traffic_exit"`
	}
	if err != nil || decodeAdminJSON(data, &q) != nil || q.Enabled == nil || q.Days == nil || q.TrafficGB == nil || q.Strategy == nil ||
		q.DeviceLimit == nil || q.InternalSquad == nil || q.ExternalSquad == nil || q.ResetTrafficExit == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminGraceProvider](s, w)
	if !ok {
		return
	}
	g := model.GraceConfig{Enabled: *q.Enabled, Days: *q.Days, TrafficGB: *q.TrafficGB, Strategy: *q.Strategy, DeviceLimit: *q.DeviceLimit,
		InternalSquad: *q.InternalSquad, ExternalSquad: *q.ExternalSquad, ResetTrafficExit: *q.ResetTrafficExit}
	if p.AdminWebSetGrace(r.Context(), g) != nil {
		http.Error(w, "invalid grace", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
