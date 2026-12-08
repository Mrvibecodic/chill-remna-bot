package web

import (
	"context"
	"net/http"
	"remnabot/internal/model"
)

type adminDevicesProvider interface {
	AdminWebDevices() model.DevicesConfig
	AdminWebSetDevices(context.Context, model.DevicesConfig) error
}

func (s *Server) handleAdminDevices(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminDevicesProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebDevices())
}
func (s *Server) handleAdminDevicesSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		List     *bool `json:"list"`
		Platform *bool `json:"platform"`
		Model    *bool `json:"model"`
		UA       *bool `json:"ua"`
		HWID     *bool `json:"hwid"`
		Dates    *bool `json:"dates"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || q.List == nil || q.Platform == nil || q.Model == nil || q.UA == nil || q.HWID == nil || q.Dates == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminDevicesProvider](s, w)
	if !ok {
		return
	}
	next := model.DevicesConfig{List: *q.List, Platform: *q.Platform, Model: *q.Model, UA: *q.UA, HWID: *q.HWID, Dates: *q.Dates}
	if err = p.AdminWebSetDevices(r.Context(), next); err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
