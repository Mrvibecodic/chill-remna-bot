package web

import (
	"context"
	"errors"
	"net/http"

	"remnabot/internal/model"
)

type adminGeoCheckProvider interface {
	AdminWebGeoCheck(context.Context) model.AdminWebGeoCheck
	AdminWebSetGeoCheck(context.Context, model.GeoCheckConfig) error
	AdminWebRunGeoCheck(context.Context) error
	AdminWebGeoReport(ctx context.Context, node string) (model.AdminGeoReport, error)
}

func (s *Server) handleAdminGeoCheck(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebGeoCheck(adminLangCtx(r)))
}

func (s *Server) handleAdminGeoCheckSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 512*1024)
	var q struct {
		Enabled *bool              `json:"enabled"`
		Days    *int               `json:"days"`
		Blocks  *[]string          `json:"blocks"`
		Hidden  *[]string          `json:"hidden"`
		Exits   *map[string]string `json:"exits"`
	}
	if err != nil || decodeAdminJSON(data, &q) != nil || q.Enabled == nil || q.Days == nil || q.Blocks == nil || q.Hidden == nil || q.Exits == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	g := model.GeoCheckConfig{Enabled: *q.Enabled, Days: *q.Days, Blocks: *q.Blocks, Hidden: *q.Hidden, Exits: *q.Exits}
	if !g.Valid() {
		http.Error(w, "invalid geocheck", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetGeoCheck(r.Context(), g) != nil {
		http.Error(w, "geocheck not saved", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminGeoCheckRun(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebRunGeoCheck(r.Context()) != nil {
		http.Error(w, "panel unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) handleAdminGeoReport(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	report, err := p.AdminWebGeoReport(adminLangCtx(r), r.PathValue("node"))
	switch {
	case errors.Is(err, model.ErrGeoNoReport):
		http.Error(w, "no report", http.StatusNotFound)
	case err != nil:
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	default:
		writeJSON(w, http.StatusOK, report)
	}
}
