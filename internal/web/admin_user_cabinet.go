package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminUserCabinetProvider interface {
	AdminWebUserCabinet() (model.AdminWebUserCabinet, error)
	AdminWebSetUserCabinet(context.Context, model.AdminWebUserCabinet) error
	AdminWebRevokeUserCabinetSessions(context.Context) error
}

func (s *Server) handleAdminUserCabinetRevoke(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	var q struct {
		Confirm *bool `json:"confirm"`
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if decodeAdminJSON(body, &q) != nil || q.Confirm == nil || !*q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserCabinetProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebRevokeUserCabinetSessions(r.Context()) != nil {
		http.Error(w, "save failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminUserCabinet(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminUserCabinetProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebUserCabinet()
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleAdminUserCabinetSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 16384)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Enabled     *bool   `json:"enabled"`
		Path        *string `json:"path"`
		Approval    *string `json:"approval"`
		Title       *string `json:"title"`
		Description *string `json:"description"`
		Favicon     *string `json:"favicon"`
		AntiFP      *bool   `json:"anti_fp"`
		TGLoginNew  *bool   `json:"tg_login_new"`
		ChatSrc     *string `json:"chat_src"`
		ChatAll     *bool   `json:"chat_all"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Enabled == nil || q.Path == nil || q.Approval == nil || q.Title == nil || q.Description == nil || q.Favicon == nil || q.AntiFP == nil || q.TGLoginNew == nil || q.ChatSrc == nil || q.ChatAll == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUserCabinetProvider](s, w)
	if !ok {
		return
	}
	in := model.AdminWebUserCabinet{Enabled: *q.Enabled, Path: *q.Path, Approval: *q.Approval, Title: *q.Title, Description: *q.Description, Favicon: *q.Favicon, AntiFP: *q.AntiFP, TGLoginNew: *q.TGLoginNew, ChatSrc: *q.ChatSrc, ChatAll: *q.ChatAll}
	if p.AdminWebSetUserCabinet(r.Context(), in) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
