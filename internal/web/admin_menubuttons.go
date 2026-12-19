package web

import (
	"context"
	"errors"
	"net/http"

	"remnabot/internal/model"
)

// Свои кнопки главного меню — раздел «Интерфейс → Кнопки меню» бота.

type adminMenuButtonsProvider interface {
	AdminWebMenuButtons() model.AdminMenuButtons
	AdminWebSetMenuButtonsTop(context.Context, bool) error
	AdminWebAddMenuButton(context.Context, string, string, string) (string, error)
	AdminWebEditMenuButton(context.Context, string, model.AdminMenuButtonChange) error
	AdminWebMoveMenuButton(context.Context, string, int) error
	AdminWebDeleteMenuButton(context.Context, string) error
	AdminWebSetMenuButtonIcon(context.Context, string, string) error
}

func (s *Server) handleAdminMenuButtons(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminMenuButtonsProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebMenuButtons())
}

// handleAdminMenuButtonsSave — одно действие за запрос: action задаёт, какие
// поля обязательны.
func (s *Server) handleAdminMenuButtonsSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 8192)
	var q struct {
		Action string                       `json:"action"`
		ID     string                       `json:"id"`
		Top    *bool                        `json:"top"`
		Kind   string                       `json:"kind"`
		Text   string                       `json:"text"`
		URL    string                       `json:"url"`
		Delta  int                          `json:"delta"`
		Icon   *string                      `json:"icon"`
		Change *model.AdminMenuButtonChange `json:"change"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminMenuButtonsProvider](s, w)
	if !ok {
		return
	}
	ctx := r.Context()
	out := map[string]any{"ok": true}
	switch {
	case q.Action == "top" && q.Top != nil:
		err = p.AdminWebSetMenuButtonsTop(ctx, *q.Top)
	case q.Action == "add":
		var id string
		id, err = p.AdminWebAddMenuButton(ctx, q.Kind, q.Text, q.URL)
		out["id"] = id
	case q.Action == "edit" && q.Change != nil:
		err = p.AdminWebEditMenuButton(ctx, q.ID, *q.Change)
	case q.Action == "move":
		err = p.AdminWebMoveMenuButton(ctx, q.ID, q.Delta)
	case q.Action == "delete":
		err = p.AdminWebDeleteMenuButton(ctx, q.ID)
	case q.Action == "icon" && q.Icon != nil:
		err = p.AdminWebSetMenuButtonIcon(ctx, q.ID, *q.Icon)
	default:
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var refusal model.AdminMenuButtonError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, out)
	case errors.As(err, &refusal):
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": refusal.Code})
	case errors.Is(err, model.ErrMenuButtonGone):
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "gone"})
	case errors.Is(err, model.ErrMenuButtonsFull):
		writeJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": "full"})
	default:
		http.Error(w, "operation failed", http.StatusConflict)
	}
}
