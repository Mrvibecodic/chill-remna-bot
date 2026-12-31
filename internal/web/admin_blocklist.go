package web

import (
	"context"
	"errors"
	"net/http"

	"remnabot/internal/model"
)

type adminBlocklistProvider interface {
	AdminWebBlocklist(context.Context) (int, error)
	AdminWebBlocklistImport(context.Context, []byte) (model.AdminBlocklistImport, error)
	AdminWebBlocklistClear(context.Context) (int64, error)
}

func (s *Server) handleAdminBlocklist(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminBlocklistProvider](s, w, r, false)
	if !ok {
		return
	}
	n, err := p.AdminWebBlocklist(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"count": n})
}

// handleAdminBlocklistImport принимает сам txt телом запроса.
func (s *Server) handleAdminBlocklistImport(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminBlocklistProvider](s, w, r, true)
	if !ok {
		return
	}
	data, err := readAllLimited(r, model.BlocklistMaxBytes)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	res, err := p.AdminWebBlocklistImport(r.Context(), data)
	if errors.Is(err, model.ErrBlocklistFile) {
		http.Error(w, "invalid file", http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleAdminBlocklistClear(w http.ResponseWriter, r *http.Request) {
	p, ok := adminAccess[adminBlocklistProvider](s, w, r, true)
	if !ok {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Confirm bool `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	n, err := p.AdminWebBlocklistClear(r.Context())
	if err != nil {
		http.Error(w, "operation failed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"count": n})
}
