package web

import (
	"context"
	"net/http"
	"remnabot/internal/i18n"
	"remnabot/internal/model"
	"time"
)

type adminAnalyticsProvider interface {
	AdminWebAnalytics(context.Context) (model.AdminWebAnalytics, error)
}

type adminAnalyticsPeriodProvider interface {
	AdminWebAnalyticsPeriod(context.Context, string, string) (model.AdminWebAnalyticsPeriod, error)
}

func (s *Server) handleAdminAnalyticsPeriod(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if len(from) != 10 || len(to) != 10 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	start, startErr := time.Parse("2006-01-02", from)
	end, endErr := time.Parse("2006-01-02", to)
	if startErr != nil || endErr != nil || end.Before(start) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminAnalyticsPeriodProvider](s, w)
	if !ok {
		return
	}
	result, err := p.AdminWebAnalyticsPeriod(i18n.WithLanguage(r.Context(), r.Header.Get("X-Admin-Language")), from, to)
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleAdminAnalytics(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminAnalyticsProvider](s, w)
	if !ok {
		return
	}
	d, err := p.AdminWebAnalytics(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, http.StatusOK, d)
}
