package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminPromosProvider interface {
	AdminWebPromos(context.Context) ([]model.PromoCode, error)
	AdminWebCreatePromo(context.Context, string) error
	AdminWebDeletePromo(context.Context, string) error
}

func (s *Server) handleAdminPromos(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPromosProvider](s, w)
	if !ok {
		return
	}
	items, err := p.AdminWebPromos(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	username := ""
	if s.mini != nil {
		username = s.mini.CabinetBotUsername()
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "bot_username": username})
}

func (s *Server) adminPromoMutation(w http.ResponseWriter, r *http.Request, del bool) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 4096)
	var req struct {
		Value string `json:"value"`
	}
	if err != nil || decodeAdminJSON(data, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPromosProvider](s, w)
	if !ok {
		return
	}
	if del {
		err = p.AdminWebDeletePromo(r.Context(), req.Value)
	} else {
		err = p.AdminWebCreatePromo(r.Context(), req.Value)
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
func (s *Server) handleAdminPromoCreate(w http.ResponseWriter, r *http.Request) {
	s.adminPromoMutation(w, r, false)
}
func (s *Server) handleAdminPromoDelete(w http.ResponseWriter, r *http.Request) {
	s.adminPromoMutation(w, r, true)
}

type adminPromoCardProvider interface {
	AdminWebSetPromoDisabled(context.Context, string, bool) error
	AdminWebPromoUses(context.Context, string, int) (*model.AdminPromoUses, error)
}

// handleAdminPromoDisabled отключает или включает код, как кнопка карточки
// кода в боте. Код и его активации остаются.
func (s *Server) handleAdminPromoDisabled(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 4096)
	var req struct {
		Value    string `json:"value"`
		Disabled *bool  `json:"disabled"`
	}
	if err != nil || decodeAdminJSON(data, &req) != nil || req.Disabled == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPromoCardProvider](s, w)
	if !ok {
		return
	}
	err = p.AdminWebSetPromoDisabled(r.Context(), req.Value, *req.Disabled)
	if errors.Is(err, model.ErrPromoNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleAdminPromoUses — кто, когда и где активировал код.
func (s *Server) handleAdminPromoUses(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 0 || page > 100000 {
		page = 0
	}
	p, ok := adminProvider[adminPromoCardProvider](s, w)
	if !ok {
		return
	}
	out, err := p.AdminWebPromoUses(r.Context(), r.URL.Query().Get("code"), page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
