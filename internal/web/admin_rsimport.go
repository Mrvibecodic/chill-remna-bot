package web

import (
	"context"
	"net/http"

	"remnabot/internal/model"
)

type adminRSProvider interface {
	AdminWebRSPreview([]byte, string) (model.AdminWebRSPreview, error)
	AdminWebRSApply(context.Context, string, string, map[string]string) error
}

func (s *Server) handleAdminRSPreview(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	rc := extendAdminUpload(w)
	data, err := readAllLimited(r, 20<<20)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	adminUploadRead(rc)
	p, ok := adminProvider[adminRSProvider](s, w)
	if !ok {
		return
	}
	out, err := p.AdminWebRSPreview(data, adminPlanIOOwner(r))
	if err != nil {
		http.Error(w, "invalid file", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAdminRSApply(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 65536)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Nonce   string            `json:"nonce"`
		Confirm bool              `json:"confirm"`
		Links   map[string]string `json:"links"`
	}
	if decodeAdminJSON(body, &q) != nil || len(q.Nonce) != 32 || !q.Confirm || len(q.Links) > 500 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminRSProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebRSApply(r.Context(), q.Nonce, adminPlanIOOwner(r), q.Links) != nil {
		http.Error(w, "import unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}
