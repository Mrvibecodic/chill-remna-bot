package web

import (
	"net/http"

	"remnabot/internal/model"
)

type adminDatabaseProvider interface {
	AdminWebDatabaseStatus() model.AdminDatabaseStatus
	AdminWebSwitchDatabase(string, string, string) error
}

type adminDatabaseProgressAccessProvider interface {
	AdminWebDatabaseProgressAccess() (model.AdminCabinetConfig, int64)
}

func adminDatabaseStatusRead(r *http.Request) bool {
	return r.URL.Path == "/api/admin/database" && (r.Method == http.MethodGet || r.Method == http.MethodHead)
}

type adminReconfigureProvider interface {
	AdminWebReconfigure(model.AdminReconfigure) error
}

func (s *Server) handleAdminReconfigure(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 24*1024)
	var change model.AdminReconfigure
	if err != nil || decodeAdminJSON(data, &change) != nil || !change.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminReconfigureProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebReconfigure(change); err != nil {
		http.Error(w, "reconfiguration unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
}

func (s *Server) handleAdminDatabaseStatus(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminDatabaseProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebDatabaseStatus())
}

func (s *Server) handleAdminDatabaseSwitch(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var change struct {
		Expected string `json:"expected"`
		Kind     string `json:"kind"`
		DSN      string `json:"dsn"`
		Confirm  bool   `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &change) != nil || !change.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminDatabaseProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebSwitchDatabase(change.Expected, change.Kind, change.DSN); err != nil {
		http.Error(w, "database switch unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
}
