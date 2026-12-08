package web

import (
	"context"
	"net/http"
	"remnabot/internal/model"
)

type adminAddSubProvider interface {
	AdminWebAddSub() model.AddSubConfig
	AdminWebSetAddSub(context.Context, bool, int, string, string, []string) error
}

type adminAddSubSyncProvider interface {
	AdminWebAddSubSyncing() bool
	AdminWebStartAddSubSync(context.Context, bool) error
}

func (s *Server) handleAdminAddSubSync(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminAddSubSyncProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, 200, map[string]bool{"running": p.AdminWebAddSubSyncing()})
}

func (s *Server) handleAdminAddSubSyncStart(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Confirm      *bool `json:"confirm"`
		OnlyExisting *bool `json:"only_existing"`
	}
	if decodeAdminJSON(data, &q) != nil || q.Confirm == nil || !*q.Confirm || q.OnlyExisting == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminAddSubSyncProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebStartAddSubSync(r.Context(), *q.OnlyExisting) != nil {
		http.Error(w, "unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, 202, map[string]bool{"started": true})
}

func (s *Server) handleAdminAddSub(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminAddSubProvider](s, w)
	if !ok {
		return
	}
	c := p.AdminWebAddSub()
	writeJSON(w, 200, map[string]any{"enabled": c.Enabled, "traffic_gb": c.TrafficGB, "name": c.Name, "description": c.Description, "squads": c.InternalSquads})
}
func (s *Server) handleAdminAddSubSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 16384)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Enabled     *bool     `json:"enabled"`
		Traffic     *int      `json:"traffic_gb"`
		Name        *string   `json:"name"`
		Description *string   `json:"description"`
		Squads      *[]string `json:"squads"`
	}
	if decodeAdminJSON(data, &q) != nil || q.Enabled == nil || q.Traffic == nil || q.Name == nil || q.Description == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminAddSubProvider](s, w)
	if !ok {
		return
	}
	var squads []string
	if q.Squads != nil {
		squads = *q.Squads
		if squads == nil {
			squads = []string{}
		}
	}
	if p.AdminWebSetAddSub(r.Context(), *q.Enabled, *q.Traffic, *q.Name, *q.Description, squads) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
