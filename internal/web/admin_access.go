package web

import (
	"context"
	"net/http"
)

type adminAccessModeProvider interface {
	AdminWebAccessMode() string
	AdminWebSetAccessMode(context.Context, string, bool) (int64, error)
}

func (s *Server) handleAdminAccessMode(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminAccessModeProvider](s, w)
	if !ok {
		return
	}
	out := map[string]any{"mode": p.AdminWebAccessMode()}
	if rp, ok := s.handlers.(adminRefAccessProvider); ok {
		on, referral := rp.AdminWebRefAccess()
		out["ref_access"], out["referral_enabled"] = on, referral
	}
	writeJSON(w, http.StatusOK, out)
}

type adminRefAccessProvider interface {
	AdminWebRefAccess() (on, referral bool)
	AdminWebSetRefAccess(context.Context, bool) error
}

// handleAdminRefAccessSave — «реферальная ссылка открывает доступ» в режиме
// «по приглашениям», как кнопка в разделе доступа бота.
func (s *Server) handleAdminRefAccessSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 256)
	var q struct {
		Enabled *bool `json:"enabled"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || q.Enabled == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminRefAccessProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebSetRefAccess(r.Context(), *q.Enabled); err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
func (s *Server) handleAdminAccessModeSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Mode    string `json:"mode"`
		Keep    *bool  `json:"keep_existing"`
		Confirm bool   `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || q.Keep == nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminAccessModeProvider](s, w)
	if !ok {
		return
	}
	n, err := p.AdminWebSetAccessMode(r.Context(), q.Mode, *q.Keep)
	if err != nil {
		http.Error(w, "operation may be partial; check settings", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "granted": n})
}
