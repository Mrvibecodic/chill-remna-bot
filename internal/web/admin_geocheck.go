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
	AdminWebGeoPreview(context.Context) (AdminGeoPreview, error)
	AdminWebGeoReputation(context.Context) (model.AdminGeoReputation, error)
	AdminWebGeoFind(ctx context.Context, screen model.GeoScreen, sel MiniGeoSel) (MiniGeoFindDTO, error)
	AdminWebGeoTexts(page int) ([]model.AdminWebTextItem, int, string)
}

// AdminGeoPreview — кнопка раздела и страница, как их видит пользователь.
type AdminGeoPreview struct {
	Button string     `json:"button"`
	Style  string     `json:"style,omitempty"`
	Page   MiniGeoDTO `json:"page"`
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
		View    *model.GeoView     `json:"view"`
	}
	if err != nil || decodeAdminJSON(data, &q) != nil || q.Enabled == nil || q.Days == nil || q.Blocks == nil || q.Hidden == nil || q.Exits == nil || q.View == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	g := model.GeoCheckConfig{Enabled: *q.Enabled, Days: *q.Days, Blocks: *q.Blocks, Hidden: *q.Hidden, Exits: *q.Exits, View: *q.View}
	if !g.Valid() {
		http.Error(w, "invalid geocheck", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	switch err := p.AdminWebSetGeoCheck(r.Context(), g); {
	case errors.Is(err, model.ErrGeoIconRejected):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "icon_rejected"})
	case err != nil:
		http.Error(w, "geocheck not saved", http.StatusBadRequest)
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func (s *Server) handleAdminGeoTexts(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	page, ok := queryPage(r)
	if !ok {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	items, total, language := p.AdminWebGeoTexts(page)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page, "language": language})
}

func (s *Server) handleAdminGeoPreview(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	preview, err := p.AdminWebGeoPreview(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}

func (s *Server) handleAdminGeoReputation(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	reputation, err := p.AdminWebGeoReputation(adminLangCtx(r))
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, reputation)
}

// adminGeoFindPath — предпросмотр экрана: он ничего не меняет и в журнал
// действий не попадает.
const adminGeoFindPath = "/api/admin/geocheck/find"

// handleAdminGeoFind — экран конструктора вживую: Screen ещё не сохранён.
func (s *Server) handleAdminGeoFind(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 256*1024)
	var q struct {
		Screen model.GeoScreen `json:"screen"`
		Select MiniGeoSel      `json:"select"`
	}
	if err != nil || decodeAdminJSON(data, &q) != nil || !q.Screen.Valid() {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminGeoCheckProvider](s, w)
	if !ok {
		return
	}
	dto, err := p.AdminWebGeoFind(adminLangCtx(r), q.Screen, q.Select)
	if err != nil {
		http.Error(w, "geocheck unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, dto)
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
