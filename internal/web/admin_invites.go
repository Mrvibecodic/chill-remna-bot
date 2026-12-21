package web

import (
	"context"
	"net/http"
	"remnabot/internal/model"
	"strconv"
)

type adminInvitesProvider interface {
	AdminWebInvites(context.Context) ([]model.Invite, error)
	AdminWebCreateInvite(context.Context, int, int, string) (model.Invite, string, error)
	AdminWebEditInvite(context.Context, string, string) error
	AdminWebInviteUses(context.Context, string, int) ([]model.InviteUse, int, error)
}

func (s *Server) handleAdminInvites(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminInvitesProvider](s, w, r, false)
	if !ok {
		return
	}
	items, err := p.AdminWebInvites(r.Context())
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
func (s *Server) handleAdminInviteCreate(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminInvitesProvider](s, w, r, true)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Days *int   `json:"days"`
		Uses *int   `json:"uses"`
		Note string `json:"note"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || q.Days == nil || q.Uses == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	inv, link, err := p.AdminWebCreateInvite(r.Context(), *q.Days, *q.Uses, q.Note)
	if err != nil {
		http.Error(w, "create failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invite": inv, "link": link})
}
func (s *Server) handleAdminInviteRevoke(w http.ResponseWriter, r *http.Request) {
	s.handleAdminInviteEdit(w, r, "revoke")
}

func (s *Server) handleAdminInviteDelete(w http.ResponseWriter, r *http.Request) {
	s.handleAdminInviteEdit(w, r, "delete")
}

func (s *Server) handleAdminInviteEdit(w http.ResponseWriter, r *http.Request, action string) {
	p, ok := adminAccess[adminInvitesProvider](s, w, r, true)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Confirm bool `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err = p.AdminWebEditInvite(r.Context(), r.PathValue("code"), action); err != nil {
		http.Error(w, "operation failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
func (s *Server) handleAdminInviteUses(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminInvitesProvider](s, w, r, false)
	if !ok {
		return
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	items, total, err := p.AdminWebInviteUses(r.Context(), r.PathValue("code"), page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	ids := make([]int64, len(items))
	for i := range items {
		ids[i] = items[i].TelegramID
	}
	refs := s.userRefs(r.Context(), ids)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		id := strconv.FormatInt(item.TelegramID, 10)
		user, ok := refs[item.TelegramID]
		if !ok {
			user = model.AdminUserRef{ID: id}
		}
		out = append(out, map[string]any{"id": id, "created_at": item.CreatedAt, "user": user})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": total, "page": page})
}
