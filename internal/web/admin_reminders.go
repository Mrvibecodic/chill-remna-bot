package web

import (
	"context"
	"net/http"
	"remnabot/internal/model"
)

type adminRemindersProvider interface {
	AdminWebReminders() model.RemindersConfig
	AdminWebSetReminders(context.Context, model.RemindersConfig) error
}

func (s *Server) handleAdminReminders(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminRemindersProvider](s, w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, p.AdminWebReminders())
}
func (s *Server) handleAdminRemindersSave(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		Enabled         *bool  `json:"enabled"`
		TrialEnabled    *bool  `json:"trial_enabled"`
		TrialDaysBefore *int   `json:"trial_days_before"`
		DaysList        *[]int `json:"days_list"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil || req.Enabled == nil || req.TrialEnabled == nil || req.TrialDaysBefore == nil || req.DaysList == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminRemindersProvider](s, w)
	if !ok {
		return
	}
	next := model.RemindersConfig{Enabled: *req.Enabled, TrialEnabled: *req.TrialEnabled, TrialDaysBefore: *req.TrialDaysBefore, DaysList: *req.DaysList}
	if err := p.AdminWebSetReminders(r.Context(), next); err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
