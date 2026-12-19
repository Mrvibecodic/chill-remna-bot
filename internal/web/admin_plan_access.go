package web

import (
	"context"
	"errors"
	"net/http"

	"remnabot/internal/model"
)

type adminPlanAccessProvider interface {
	AdminWebPlanAccess(context.Context, string) (model.AdminWebPlanAccess, error)
	AdminWebSetPlanAccessMode(context.Context, string, string, bool) error
	AdminWebSetPlanAccessEntry(context.Context, string, string, bool) error
}

type adminPlanLinkProvider interface {
	AdminWebRegenPlanLink(context.Context, string) error
}

func (s *Server) handleAdminPlanAccess(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPlanAccessProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebPlanAccess(r.Context(), r.PathValue("code"))
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, 200, d)
}

func (s *Server) handleAdminPlanAccessSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 4096)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Mode    *string `json:"mode"`
		Confirm *bool   `json:"confirm"`
		Value   *string `json:"value"`
		Enabled *bool   `json:"enabled"`
	}
	if decodeAdminJSON(data, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanAccessProvider](s, w)
	if !ok {
		return
	}
	if q.Mode != nil && q.Confirm != nil && q.Value == nil && q.Enabled == nil {
		err = p.AdminWebSetPlanAccessMode(r.Context(), r.PathValue("code"), *q.Mode, *q.Confirm)
	} else if q.Mode == nil && q.Confirm == nil && q.Value != nil && q.Enabled != nil {
		err = p.AdminWebSetPlanAccessEntry(r.Context(), r.PathValue("code"), *q.Value, *q.Enabled)
	} else {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if errors.Is(err, model.ErrPlanChangePartial) {
		writeJSON(w, http.StatusMultiStatus, map[string]bool{"partial": true})
		return
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleAdminPlanLinkRegen перевыпускает ссылку на тариф: старая перестаёт
// открывать его. Тело — {"confirm":true}, как у остальных необратимых действий.
func (s *Server) handleAdminPlanLinkRegen(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 256)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Confirm bool `json:"confirm"`
	}
	if decodeAdminJSON(data, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanLinkProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebRegenPlanLink(r.Context(), r.PathValue("code")); err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
