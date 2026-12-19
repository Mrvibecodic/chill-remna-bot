package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminTextsProvider interface {
	AdminWebTexts(string, int) ([]model.AdminWebTextItem, int, string, error)
	AdminWebTextChange(context.Context, string, string, string, string, bool) ([]string, error)
	AdminWebResetTexts(context.Context, string) error
}

func (s *Server) handleAdminTexts(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 0 || page > 100000 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	p, ok := adminProvider[adminTextsProvider](s, w)
	if !ok {
		return
	}
	items, total, language, err := p.AdminWebTexts(r.URL.Query().Get("query"), page)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "language": language})
}

func (s *Server) handleAdminTextChange(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 65536)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Key             string `json:"key"`
		Action          string `json:"action"`
		Text            string `json:"text"`
		ConfirmWarnings bool   `json:"confirm_warnings"`
		Language        string `json:"language"`
		Confirm         bool   `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || len(q.Key) > 256 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTextsProvider](s, w)
	if !ok {
		return
	}
	if q.Action == "reset_all" {
		if !q.Confirm || q.Key != "" || q.Text != "" || (q.Language != "ru" && q.Language != "en") {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := p.AdminWebResetTexts(r.Context(), q.Language); err != nil {
			writeJSON(w, http.StatusConflict, map[string]bool{"ok": false})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	notes, err := p.AdminWebTextChange(r.Context(), q.Key, q.Action, q.Text, q.Language, q.ConfirmWarnings)
	if errors.Is(err, model.ErrTextsLanguageChanged) {
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "language_changed": true})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"ok": false, "messages": notes, "confirmation_required": err.Error() == "confirmation required"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "messages": notes})
}
