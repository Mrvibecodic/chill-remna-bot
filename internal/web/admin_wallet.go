package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminWalletProvider interface {
	AdminWebWallet(context.Context) (model.AdminWebWallet, error)
	AdminWebSetWallet(context.Context, bool, bool) error
}

func (s *Server) handleAdminWallet(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminWalletProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebWallet(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, 200, d)
}
func (s *Server) handleAdminWalletSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		TopUp        *bool `json:"topup"`
		HideForecast *bool `json:"hide_forecast"`
	}
	if decodeAdminJSON(data, &q) != nil || q.TopUp == nil || q.HideForecast == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminWalletProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetWallet(r.Context(), *q.TopUp, *q.HideForecast) != nil {
		http.Error(w, "save failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
