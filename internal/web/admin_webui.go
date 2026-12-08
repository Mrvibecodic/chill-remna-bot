package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminWebUIProvider interface {
	AdminWebUI() model.AdminWebUI
	AdminWebSetUI(context.Context, model.AdminWebUI, bool, bool) error
	AdminWebUploadLogo(context.Context, bool, []byte) error
}

func (s *Server) handleAdminWebUILogo(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	variant := r.PathValue("variant")
	if variant != "light" && variant != "dark" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	data, err := readAllLimited(r, 1<<20)
	if err != nil || len(data) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminWebUIProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebUploadLogo(r.Context(), variant == "dark", data) != nil {
		http.Error(w, "invalid image", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminWebUI(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminWebUIProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebUI())
}

func (s *Server) handleAdminWebUISave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 8192)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Design      *string `json:"design"`
		Theme       *string `json:"theme"`
		Name        *string `json:"name"`
		Accent      *string `json:"accent"`
		HideBest    *bool   `json:"hide_best"`
		LogoURL     *string `json:"logo_url"`
		LogoDarkURL *string `json:"logo_dark_url"`
		ClearLogo   *bool   `json:"clear_logo"`
		ClearDark   *bool   `json:"clear_dark"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Design == nil || q.Theme == nil || q.Name == nil || q.Accent == nil || q.HideBest == nil || q.LogoURL == nil || q.LogoDarkURL == nil || q.ClearLogo == nil || q.ClearDark == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminWebUIProvider](s, w)
	if !ok {
		return
	}
	in := model.AdminWebUI{Design: *q.Design, Theme: *q.Theme, Name: *q.Name, Accent: *q.Accent, HideBest: *q.HideBest, LogoURL: *q.LogoURL, LogoDarkURL: *q.LogoDarkURL}
	if p.AdminWebSetUI(r.Context(), in, *q.ClearLogo, *q.ClearDark) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
