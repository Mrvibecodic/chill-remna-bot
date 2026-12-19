package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminUnlinkProvider interface {
	AdminWebUnlinkPreview(context.Context, int64) (string, string, error)
	AdminWebUnlink(context.Context, int64, string) error
}

type adminLinkProvider interface {
	AdminWebLinkPreview(context.Context, int64, string) (string, string, error)
	AdminWebLink(context.Context, int64, string, string) error
}

func (s *Server) handleAdminLink(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	data, err := readAllLimited(r, 4096)
	var q struct {
		Input   string `json:"input"`
		Ref     string `json:"ref"`
		Confirm bool   `json:"confirm"`
	}
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if decodeAdminJSON(data, &q) != nil || q.Input == "" || len(q.Input) > 256 || len(q.Ref) > 256 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminLinkProvider](s, w)
	if !ok {
		return
	}
	if !q.Confirm {
		if q.Ref != "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		ref, name, err := p.AdminWebLinkPreview(r.Context(), uid, q.Input)
		if err != nil {
			http.Error(w, "unavailable", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"ref": ref, "username": name})
		return
	}
	if q.Ref == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if p.AdminWebLink(r.Context(), uid, q.Input, q.Ref) != nil {
		http.Error(w, "operation failed or target changed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminUnlinkPreview(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUnlinkProvider](s, w)
	if !ok {
		return
	}
	ref, name, err := p.AdminWebUnlinkPreview(r.Context(), uid)
	if err != nil {
		http.Error(w, "unavailable", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ref": ref, "username": name})
}

func (s *Server) handleAdminUnlink(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	data, err := readAllLimited(r, 4096)
	var q struct {
		Ref     string `json:"ref"`
		Confirm bool   `json:"confirm"`
	}
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if decodeAdminJSON(data, &q) != nil || !q.Confirm || q.Ref == "" || len(q.Ref) > 256 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminUnlinkProvider](s, w)
	if !ok {
		return
	}
	err = p.AdminWebUnlink(r.Context(), uid, q.Ref)
	if errors.Is(err, model.ErrPanelUnlinkPartial) {
		// Учётка уже отвязана в панели — это не «ничего не вышло».
		writeJSON(w, http.StatusMultiStatus, map[string]bool{"ok": true, "partial": true})
		return
	}
	if err != nil {
		http.Error(w, "operation failed or target changed", http.StatusConflict)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
