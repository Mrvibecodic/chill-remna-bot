package web

import (
	"context"
	"errors"
	"net/http"

	"remnabot/internal/model"
)

type adminPlansProvider interface {
	AdminWebPlans(context.Context) ([]model.Plan, error)
	AdminWebPlanStats(context.Context) (map[string]model.PlanUserStats, error)
	AdminWebSetPlanEnabled(context.Context, string, bool) error
}

type adminPlanTextProvider interface {
	AdminWebSetPlanText(context.Context, string, string, string) error
}

type adminPlanMoveProvider interface {
	AdminWebMovePlan(context.Context, string, int) error
}

func (s *Server) handleAdminPlanMove(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	data, err := readAllLimited(r, 1024)
	var q struct {
		Delta int `json:"delta"`
	}
	if err != nil || decodeAdminJSON(data, &q) != nil || (q.Delta != -1 && q.Delta != 1) {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanMoveProvider](s, w)
	if !ok {
		return
	}
	if p.AdminWebMovePlan(r.Context(), r.PathValue("code"), q.Delta) != nil {
		http.Error(w, "move failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type adminPlanPricingProvider interface {
	AdminWebSetPlanPricing(context.Context, string, string, string, int) error
}

type adminBasePlanQuickProvider interface {
	AdminWebSetBasePlanQuick(context.Context, int, string, int, int) error
}

type adminPlanManageProvider interface {
	AdminWebCreatePlan(context.Context, string, string) (string, error)
	AdminWebDeletePlan(context.Context, string, string) error
}

type adminPlanDeletePreviewProvider interface {
	AdminWebPlanDeletePreview(context.Context, string) (model.AdminPlanDeletePreview, error)
}

func (s *Server) handleAdminPlanDeletePreview(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPlanDeletePreviewProvider](s, w)
	if !ok {
		return
	}
	v, err := p.AdminWebPlanDeletePreview(r.Context(), r.PathValue("code"))
	if err != nil {
		http.Error(w, "preview failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) handleAdminPlanCreate(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Kind   string `json:"kind"`
		Source string `json:"source"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanManageProvider](s, w)
	if !ok {
		return
	}
	code, err := p.AdminWebCreatePlan(r.Context(), q.Kind, q.Source)
	if err != nil {
		http.Error(w, "create failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"code": code})
}
func (s *Server) handleAdminPlanDelete(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var q struct {
		Confirm bool   `json:"confirm"`
		Version string `json:"version"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || !q.Confirm || q.Version == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanManageProvider](s, w)
	if !ok {
		return
	}
	if err = p.AdminWebDeletePlan(r.Context(), r.PathValue("code"), q.Version); err != nil {
		if errors.Is(err, model.ErrPlanChanged) {
			http.Error(w, "plan changed", http.StatusConflict)
			return
		}
		http.Error(w, "delete failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminPlanPricing(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 8192)
	var q struct {
		Field  string `json:"field"`
		Value  string `json:"value"`
		Months int    `json:"months"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanPricingProvider](s, w)
	if !ok {
		return
	}
	if err = p.AdminWebSetPlanPricing(r.Context(), r.PathValue("code"), q.Field, q.Value, q.Months); err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminBasePlanQuick(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 1024)
	var q struct {
		Months      *int    `json:"months"`
		Price       *string `json:"price"`
		TrafficGB   *int    `json:"traffic_gb"`
		DeviceLimit *int    `json:"device_limit"`
	}
	if err != nil || decodeAdminJSON(body, &q) != nil || q.Months == nil || q.Price == nil || q.TrafficGB == nil || q.DeviceLimit == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminBasePlanQuickProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebSetBasePlanQuick(r.Context(), *q.Months, *q.Price, *q.TrafficGB, *q.DeviceLimit); err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminPlanText(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 16*1024)
	var req struct {
		Field string `json:"field"`
		Value string `json:"value"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlanTextProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebSetPlanText(r.Context(), r.PathValue("code"), req.Field, req.Value); err != nil {
		http.Error(w, "save failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminPlans(w http.ResponseWriter, r *http.Request) {
	if !s.adminRead(w, r) {
		return
	}
	p, ok := adminProvider[adminPlansProvider](s, w)
	if !ok {
		return
	}
	plans, err := p.AdminWebPlans(r.Context())
	if err != nil {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
		return
	}
	// Счётчики пользователей — дополнение к списку: их сбой не мешает
	// работать с тарифами, страница показывает прочерк.
	resp := map[string]any{"items": plans}
	if stats, err := p.AdminWebPlanStats(r.Context()); err == nil {
		resp["stats"] = stats
	}
	writeJSON(w, http.StatusOK, resp)
}
func (s *Server) handleAdminPlanEnabled(w http.ResponseWriter, r *http.Request) {
	if !s.adminWrite(w, r) {
		return
	}
	body, err := readAllLimited(r, 4096)
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err != nil || decodeAdminJSON(body, &req) != nil || req.Enabled == nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p, ok := adminProvider[adminPlansProvider](s, w)
	if !ok {
		return
	}
	if err := p.AdminWebSetPlanEnabled(r.Context(), r.PathValue("code"), *req.Enabled); err != nil {
		http.Error(w, "operation failed", http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
