package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminEmojiProvider interface {
	AdminWebEmojis() []model.AdminWebEmoji
	AdminWebSetEmoji(context.Context, string, string) error
}

func (s *Server) handleAdminEmojis(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	read := r.Method == http.MethodGet || r.Method == http.MethodHead
	if !s.getAdminSession(r) || (!read && (r.Method != http.MethodPost || !s.adminRequestSafe(r))) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	p, ok := adminProvider[adminEmojiProvider](s, w)
	if !ok {
		return
	}
	if read {
		writeJSON(w, http.StatusOK, map[string]any{"items": p.AdminWebEmojis()})
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Emoji string  `json:"emoji"`
		ID    *string `json:"id"`
	}
	if decodeAdminJSON(body, &q) != nil || q.ID == nil || p.AdminWebSetEmoji(r.Context(), q.Emoji, *q.ID) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
