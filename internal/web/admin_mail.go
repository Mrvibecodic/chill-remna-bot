package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminMailProvider interface {
	AdminWebMail() model.AdminWebMail
	AdminWebSetMail(context.Context, model.AdminWebMail, *string, *string) error
	AdminWebTestMail(context.Context) error
}

func (s *Server) handleAdminMailTest(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Confirm bool `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminMailProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebTestMail(r.Context()) != nil {
		http.Error(w, "delivery failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminMail(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminMailProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebMail())
}

func (s *Server) handleAdminMailSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 16384)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Enabled  *bool   `json:"enabled"`
		Mode     *string `json:"mode"`
		From     *string `json:"from"`
		FromName *string `json:"from_name"`
		Host     *string `json:"host"`
		Port     *int    `json:"port"`
		User     *string `json:"user"`
		TLS      *string `json:"tls"`
		APIURL   *string `json:"api_url"`
		Password *string `json:"password"`
		APIKey   *string `json:"api_key"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Enabled == nil || q.Mode == nil || q.From == nil || q.FromName == nil || q.Host == nil || q.Port == nil || q.User == nil || q.TLS == nil || q.APIURL == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminMailProvider](s, w)
	if !ok {
		return
	}
	in := model.AdminWebMail{Enabled: *q.Enabled, Mode: *q.Mode, From: *q.From, FromName: *q.FromName, Host: *q.Host, Port: *q.Port, User: *q.User, TLS: *q.TLS, APIURL: *q.APIURL}
	if p.AdminWebSetMail(r.Context(), in, q.Password, q.APIKey) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
