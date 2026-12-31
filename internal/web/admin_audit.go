package web

import (
	"context"
	"crypto/sha256"
	"net/http"
	"strconv"
	"strings"
	"time"

	"remnabot/internal/model"
)

type adminAuditProvider interface {
	AdminWebRecordAudit(context.Context, int64, string, string, int) error
	AdminWebAudit(context.Context, int) ([]model.AdminAuditEntry, int, error)
}

type adminAuditWriter struct {
	http.ResponseWriter
	status int
}

func (w *adminAuditWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *adminAuditWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *adminAuditWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (s *Server) auditAdmin(next http.Handler, w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || !strings.HasPrefix(r.URL.Path, "/api/admin/") || strings.HasPrefix(r.URL.Path, "/api/admin/auth/") ||
		r.URL.Path == adminGeoFindPath || !s.getAdminSession(r) {
		next.ServeHTTP(w, r)
		return
	}
	p, ok := s.handlers.(adminAuditProvider)
	if !ok {
		next.ServeHTTP(w, r)
		return
	}
	cookie, err := r.Cookie(adminCookie)
	if err != nil {
		next.ServeHTTP(w, r)
		return
	}
	hash := sha256.Sum256([]byte(cookie.Value))
	s.adminMu.Lock()
	session, ok := s.adminSessions[hash]
	s.adminMu.Unlock()
	if !ok {
		next.ServeHTTP(w, r)
		return
	}
	wrapped := &adminAuditWriter{ResponseWriter: w}
	next.ServeHTTP(wrapped, r)
	if r.Pattern == "" {
		return
	}
	status := wrapped.status
	if status == 0 {
		status = http.StatusOK
	}
	target := ""
	if raw := r.PathValue("id"); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
			target = strconv.FormatInt(id, 10)
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 3*time.Second)
	defer cancel()
	if err := p.AdminWebRecordAudit(ctx, session.adminID, r.Pattern, target, status); err != nil && s.log != nil {
		s.log.Error("admin audit write failed", "error", err)
	}
}

func (s *Server) handleAdminAudit(w http.ResponseWriter, r *http.Request) {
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
	f, filtered, valid := auditFilter(r)
	if !valid {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if filtered {
		s.handleAdminAuditFiltered(w, r, f, page)
		return
	}
	p, ok := adminProvider[adminAuditProvider](s, w)
	if !ok {
		return
	}
	items, total, err := p.AdminWebAudit(r.Context(), page)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": page})
}
