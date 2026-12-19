package web

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"remnabot/internal/model"
)

type adminPayAccessProvider interface {
	AdminWebPayAccess(string) ([]model.AdminWebPayAccessItem, error)
	AdminWebSetPayAccess(context.Context, string, string, bool) error
}

func (s *Server) handleAdminPayAccess(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPayAccessProvider](s, w)
	if !ok {
		return
	}
	items, err := p.AdminWebPayAccess(r.URL.Query().Get("place"))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleAdminPayAccessSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 4096)
	var q struct {
		Place   string `json:"place"`
		Method  string `json:"method"`
		Enabled *bool  `json:"enabled"`
	}
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || q.Enabled == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPayAccessProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebSetPayAccess(r.Context(), q.Place, q.Method, *q.Enabled); err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
