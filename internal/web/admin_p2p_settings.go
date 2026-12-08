package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminP2PSettingsProvider interface {
	AdminWebP2PSettings() model.AdminWebP2PSettings
	AdminWebSetP2PSettings(context.Context, model.AdminWebP2PSettings) error
}

func (s *Server) handleAdminP2PSettings(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminP2PSettingsProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebP2PSettings())
}

func (s *Server) handleAdminP2PSettingsSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 128<<10)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Enabled    *bool     `json:"enabled"`
		OpenForAll *bool     `json:"open_for_all"`
		Rotate     *bool     `json:"rotate"`
		Cards      *[]string `json:"cards"`
		Currency   *string   `json:"currency"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Enabled == nil || q.OpenForAll == nil || q.Rotate == nil || q.Cards == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminP2PSettingsProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetP2PSettings(r.Context(), model.AdminWebP2PSettings{Enabled: *q.Enabled, OpenForAll: *q.OpenForAll, Rotate: *q.Rotate, Cards: *q.Cards, Currency: q.Currency}) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
