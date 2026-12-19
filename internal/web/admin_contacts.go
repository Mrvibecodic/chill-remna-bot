package web

import (
	"context"
	"net/http"
)

type adminContactsProvider interface {
	AdminWebContacts() (string, string)
	AdminWebSetContacts(context.Context, string, string) error
}

func (s *Server) handleAdminContacts(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminContactsProvider](s, w)
	if !ok {
		return
	}
	g, x := p.AdminWebContacts()
	writeJSON(w, http.StatusOK, map[string]string{"group": g, "support": x})
}
func (s *Server) handleAdminContactsSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 8192)
	var q struct {
		Group   *string `json:"group"`
		Support *string `json:"support"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || q.Group == nil || q.Support == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminContactsProvider](s, w)
	if !ok {
		return
	}
	if err = p.AdminWebSetContacts(r.Context(), *q.Group, *q.Support); err != nil {
		http.Error(w, "invalid contact", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
