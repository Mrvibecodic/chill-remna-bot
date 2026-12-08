package web

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"

	"remnabot/internal/model"
)

type adminPlanIOProvider interface {
	AdminWebPlanExport(context.Context, string) ([]byte, error)
	AdminWebPlanImportPreview(context.Context, []byte, string) (model.AdminWebPlanImportPreview, error)
	AdminWebPlanImportCommit(context.Context, string, string) error
}

func adminPlanIOOwner(r *http.Request) string {
	c, err := r.Cookie(adminCookie)
	if err != nil {
		return ""
	}
	h := sha256.Sum256([]byte(c.Value))
	return hex.EncodeToString(h[:])
}

func (s *Server) handleAdminPlanExport(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPlanIOProvider](s, w)
	if !ok {
		return
	}
	data, err := p.AdminWebPlanExport(r.Context(), r.PathValue("code"))
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="plan.json"`)
	_, _ = w.Write(data)
}

func (s *Server) handleAdminPlanImportPreview(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 256<<10)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanIOProvider](s, w)
	if !ok {
		return
	}
	preview, err := p.AdminWebPlanImportPreview(r.Context(), data, adminPlanIOOwner(r))
	if err != nil {
		http.Error(w, "invalid file", http.StatusBadRequest)
		return
	}
	writeJSON(w, 200, preview)
}

func (s *Server) handleAdminPlanImportCommit(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 1024)
	var q struct {
		Nonce   string `json:"nonce"`
		Confirm bool   `json:"confirm"`
	}
	if err != nil || decodeAdminJSON(data, &q) != nil || len(q.Nonce) != 32 || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanIOProvider](s, w)
	if !ok {
		return
	}
	err = p.AdminWebPlanImportCommit(r.Context(), q.Nonce, adminPlanIOOwner(r))
	if errors.Is(err, model.ErrPlanChangePartial) {
		writeJSON(w, http.StatusMultiStatus, map[string]bool{"partial": true})
		return
	}
	if err != nil {
		http.Error(w, "import failed; check current state", http.StatusConflict)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
