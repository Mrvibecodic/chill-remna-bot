package web

import (
	"context"
	"net/http"
)

type adminBotLanguageProvider interface {
	AdminWebBotLanguage() string
	AdminWebSetBotLanguage(context.Context, string) error
}

func (s *Server) handleAdminBotLanguage(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminBotLanguageProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"language": p.AdminWebBotLanguage()})
}

func (s *Server) handleAdminBotLanguageSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	var q struct {
		Language string `json:"language"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || (q.Language != "ru" && q.Language != "en") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminBotLanguageProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetBotLanguage(r.Context(), q.Language) != nil {
		http.Error(w, "save failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
