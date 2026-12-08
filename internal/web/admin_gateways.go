package web

import (
	"context"
	"net/http"
	"remnabot/internal/model"
)

type adminHeleketProbeProvider interface {
	AdminWebHeleketProbe(context.Context) (int, []string, error)
}

func (s *Server) handleAdminHeleketProbe(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct{}
	if decodeAdminJSON(body, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminHeleketProbeProvider](s, w)
	if !ok {
		return
	}
	count, currencies, err := p.AdminWebHeleketProbe(r.Context())
	if err != nil {
		http.Error(w, "verification failed", http.StatusBadGateway)
		return
	}
	if currencies == nil {
		currencies = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": count, "currencies": currencies})
}

type adminGatewayProvider interface {
	AdminWebGateway(string) (model.AdminGatewaySettings, error)
	AdminWebSetGateway(context.Context, string, model.AdminGatewayUpdate) error
}

func (s *Server) handleAdminGateway(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminGatewayProvider](s, w)
	if !ok {
		return
	}
	v, err := p.AdminWebGateway(r.PathValue("kind"))
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
func (s *Server) handleAdminGatewaySave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 16*1024)
	var q model.AdminGatewayUpdate
	if err != nil || decodeAdminJSON(body, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminGatewayProvider](s, w)
	if !ok {
		return
	}
	if err = p.AdminWebSetGateway(r.Context(), r.PathValue("kind"), q); err != nil {
		http.Error(w, "invalid settings", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
