package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminWebhookProvider interface {
	AdminWebWebhook() model.AdminWebWebhook
	AdminWebSetWebhook(context.Context, string, string, bool, *string) error
	AdminWebSetWebhookPort(context.Context, string) error
	AdminWebApplyWebhook() error
}

type adminWebhookGuideProvider interface {
	AdminWebWebhookGuide() model.AdminWebhookGuide
}

func (s *Server) handleAdminWebhookGuide(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminWebhookGuideProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebWebhookGuide())
}

func (s *Server) handleAdminWebhookApply(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Address *string `json:"address"`
		Confirm bool    `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminWebhookProvider](s, w)
	if !ok {
		return
	}
	if q.Address != nil {
		err = p.AdminWebSetWebhookPort(r.Context(), *q.Address)
	} else {
		err = p.AdminWebApplyWebhook()
	}
	if err != nil {
		http.Error(w, "operation unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) handleAdminWebhook(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminWebhookProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebWebhook())
}

func (s *Server) handleAdminWebhookSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 8192)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Base   *string `json:"public_base_url"`
		Domain *string `json:"domain"`
		TLS    *bool   `json:"tls"`
		Secret *string `json:"secret"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Base == nil || q.Domain == nil || q.TLS == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminWebhookProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetWebhook(r.Context(), *q.Base, *q.Domain, *q.TLS, q.Secret) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
