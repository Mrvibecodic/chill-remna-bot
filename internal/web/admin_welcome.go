package web

import (
	"context"
	"errors"
	"net/http"

	"remnabot/internal/model"
)

type adminWelcomeProvider interface {
	AdminWebWelcome() model.AdminWebWelcome
	AdminWebSetWelcome(context.Context, string, string) error
	AdminWebUploadWelcome(context.Context, []byte) error
}

type adminWelcomeFormattingProvider interface {
	AdminWebSetWelcomeFormatted(context.Context, string, string, []model.AdminWelcomeEntity) error
}

func (s *Server) handleAdminWelcomeImage(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 5<<20)
	if err != nil || len(data) == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminWelcomeProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebUploadWelcome(r.Context(), data) != nil {
		http.Error(w, "upload failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminWelcome(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminWelcomeProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebWelcome())
}

func (s *Server) handleAdminWelcomeSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 65536)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Field    string                      `json:"field"`
		Value    *string                     `json:"value"`
		Confirm  bool                        `json:"confirm"`
		Revision string                      `json:"revision"`
		Entities *[]model.AdminWelcomeEntity `json:"entities"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Value == nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminWelcomeProvider](s, w)
	if !ok {
		return
	}
	if q.Revision != "" || q.Entities != nil {
		if q.Field != "text" || len(q.Revision) != 64 || q.Entities == nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		formatter, ok := p.(adminWelcomeFormattingProvider)
		if !ok {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		err = formatter.AdminWebSetWelcomeFormatted(r.Context(), *q.Value, q.Revision, *q.Entities)
	} else {
		err = p.AdminWebSetWelcome(r.Context(), q.Field, *q.Value)
	}
	if errors.Is(err, model.ErrAdminWelcomeChanged) {
		http.Error(w, "welcome changed", http.StatusConflict)
		return
	}
	if err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
