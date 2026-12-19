package web

import (
	"context"
	"errors"
	"net/http"

	"remnabot/internal/model"
)

type adminPanelProvider interface {
	AdminWebPanel() model.AdminWebPanel
	AdminWebPanelCheck(context.Context) (int, error)
	AdminWebPanelConnection(context.Context, string, string, string, string, bool) (string, error)
	AdminWebPanelSecret(context.Context, string, string) error
	AdminWebSetSubdomain(context.Context, string) error
}

func (s *Server) handleAdminPanelSubdomain(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Domain *string `json:"domain"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Domain == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPanelProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetSubdomain(r.Context(), *q.Domain) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminPanel(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPanelProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebPanel())
}

func (s *Server) handleAdminPanelCheck(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPanelProvider](s, w)
	if !ok {
		return
	}
	count, err := p.AdminWebPanelCheck(r.Context())
	if err != nil {
		http.Error(w, "panel unavailable", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"users": count})
}

func (s *Server) handleAdminPanelSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 8192)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Field    string  `json:"field"`
		Value    *string `json:"value"`
		Token    string  `json:"token"`
		Force    bool    `json:"force"`
		Expected string  `json:"expected"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Value == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPanelProvider](s, w)
	if !ok {
		return
	}
	var stamp string
	switch q.Field {
	case "url", "token":
		stamp, err = p.AdminWebPanelConnection(r.Context(), q.Field, *q.Value, q.Token, q.Expected, q.Force)
	case "api_key", "cookie":
		if q.Force || q.Token != "" || q.Expected != "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		err = p.AdminWebPanelSecret(r.Context(), q.Field, *q.Value)
	default:
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case errors.Is(err, model.ErrPanelVerification):
		writeJSON(w, http.StatusConflict, map[string]any{"verification_failed": true, "expected": stamp})
	case errors.Is(err, model.ErrPanelChanged):
		writeJSON(w, http.StatusConflict, map[string]any{"changed": true})
	case errors.Is(err, model.ErrPanelTokenRequired):
		writeJSON(w, http.StatusBadRequest, map[string]any{"token_required": true})
	default:
		http.Error(w, "save failed", http.StatusBadRequest)
	}
}
