package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"remnabot/internal/model"
)

type adminTorrentProvider interface {
	AdminWebTorrent() model.AdminWebTorrent
	AdminWebSetTorrent(context.Context, bool, bool, int) error
	AdminWebTorrentReports(context.Context, int) ([]model.AdminWebTorrentReport, int, error)
	AdminWebTorrentUnblock(context.Context, string) error
	AdminWebTorrentIgnore(context.Context, int64) (int, bool, error)
	AdminWebTorrentText(context.Context, string) error
}

type adminUserTorrentProvider interface {
	AdminWebUserTorrentReports(context.Context, int64, int) ([]model.AdminWebTorrentReport, int, error)
}

type adminTorrentCountsProvider interface {
	AdminWebTorrentCounts(context.Context) (int, int, error)
}

func (s *Server) handleAdminTorrentCounts(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminTorrentCountsProvider](s, w)
	if !ok {
		return
	}
	total, recent, err := p.AdminWebTorrentCounts(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"total": total, "last_30_days": recent})
}

func (s *Server) handleAdminUserTorrentReports(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	uid, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || uid == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		page, err = strconv.Atoi(raw)
		if err != nil || page < 0 || page > 100000 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	p, ok := adminProvider[adminUserTorrentProvider](s, w)
	if !ok {
		return
	}
	items, total, err := p.AdminWebUserTorrentReports(r.Context(), uid, page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}

func (s *Server) handleAdminTorrentTest(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	p, ok := adminProvider[adminTorrentTestProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebTorrentTest(r.Context()) != nil {
		http.Error(w, "delivery failed", http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminTorrentText(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 32768)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Text    *string `json:"text"`
		Confirm bool    `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Text == nil || !q.Confirm {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTorrentProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebTorrentText(r.Context(), *q.Text) != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminTorrentAction(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Value   string `json:"value"`
		Confirm bool   `json:"confirm"`
	}
	if decodeAdminJSON(body, &q) != nil || !q.Confirm || len(q.Value) == 0 || len(q.Value) > 64 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTorrentProvider](s, w)
	if !ok {
		return
	}
	switch r.PathValue("action") {
	case "unblock":
		err := p.AdminWebTorrentUnblock(r.Context(), q.Value)
		if errors.Is(err, model.ErrTorrentUnblockPartial) {
			writeJSON(w, http.StatusMultiStatus, map[string]any{"ok": true, "partial": true})
			return
		}
		if err != nil {
			http.Error(w, "operation failed", http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	case "ignore":
		uid, err := strconv.ParseInt(q.Value, 10, 64)
		if err != nil || uid <= 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		changed, already, err := p.AdminWebTorrentIgnore(r.Context(), uid)
		if err != nil && changed == 0 {
			http.Error(w, "operation failed", http.StatusBadGateway)
			return
		}
		status := http.StatusOK
		if err != nil {
			status = http.StatusMultiStatus
		}
		writeJSON(w, status, map[string]any{"changed": changed, "already": already, "partial": err != nil})
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) handleAdminTorrent(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminTorrentProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebTorrent())
}

func (s *Server) handleAdminTorrentSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	var q struct {
		Admin *bool `json:"notify_admin"`
		User  *bool `json:"notify_user"`
		Limit *int  `json:"strike_limit"`
	}
	if decodeAdminJSON(body, &q) != nil || q.Admin == nil || q.User == nil || q.Limit == nil || *q.Limit < 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminTorrentProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebSetTorrent(r.Context(), *q.Admin, *q.User, *q.Limit) != nil {
		http.Error(w, "save failed", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminTorrentReports(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	page := 0
	if raw := r.URL.Query().Get("page"); raw != "" {
		var err error
		page, err = strconv.Atoi(raw)
		if err != nil || page < 0 || page > 100000 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
	}
	p, ok := adminProvider[adminTorrentProvider](s, w)
	if !ok {
		return
	}
	items, total, err := p.AdminWebTorrentReports(r.Context(), page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}

type adminTorrentTestProvider interface {
	AdminWebTorrentTest(context.Context) error
}
