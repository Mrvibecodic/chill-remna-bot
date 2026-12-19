package web

import (
	"context"
	"net/http"
	"remnabot/internal/model"
)

type adminYooMoneyProvider interface {
	AdminWebYooMoney() model.AdminYooMoneySettings
	AdminWebSetYooMoney(context.Context, model.AdminYooMoneyUpdate) error
}
type adminYooMoneyActions interface {
	AdminWebYooMoneyAuthURL() (string, error)
	AdminWebYooMoneyVerify(context.Context) (string, error)
}

func (s *Server) adminYooMoneyAction(w http.ResponseWriter, r *http.Request, auth bool) {
	if !s.adminWrite(w, r) {
		return
	}
	p, ok := adminProvider[adminYooMoneyActions](s, w)
	if !ok {
		return
	}
	var value string
	var err error
	if auth {
		value, err = p.AdminWebYooMoneyAuthURL()
	} else {
		value, err = p.AdminWebYooMoneyVerify(r.Context())
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"value": value})
}
func (s *Server) handleAdminYooMoneyAuthURL(w http.ResponseWriter, r *http.Request) {
	s.adminYooMoneyAction(w, r, true)
}
func (s *Server) handleAdminYooMoneyVerify(w http.ResponseWriter, r *http.Request) {
	s.adminYooMoneyAction(w, r, false)
}
func (s *Server) handleAdminYooMoney(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminYooMoneyProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebYooMoney())
}
func (s *Server) handleAdminYooMoneySave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 16*1024)
	var q model.AdminYooMoneyUpdate
	if err != nil || decodeAdminJSON(body, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminYooMoneyProvider](s, w)
	if !ok {
		return
	}
	if err = p.AdminWebSetYooMoney(r.Context(), q); err != nil {
		http.Error(w, "settings not saved; verify wallet and values", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
